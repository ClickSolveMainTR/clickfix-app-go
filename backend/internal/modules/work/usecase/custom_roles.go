package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	maxRoleName        = 100
	maxRoleDescription = 500
)

// grantor is what the caller may put into a role or give away (TMS-9): only
// what they have themselves. tenant.work.admin may give anything.
type grantor struct {
	admin bool
	held  authz.Held
}

func (g grantor) has(relation string, objects ...authz.Object) bool {
	return g.admin || !slices.ContainsFunc(objects, func(o authz.Object) bool { return !g.held.Has(relation, o) })
}

func (g grantor) hasPermissions(names []string, objects ...authz.Object) bool {
	return !slices.ContainsFunc(names, func(p string) bool { return !g.has(authz.PermissionRelation(p), objects...) })
}

// lastingGrantor is the grantor for custom roles themselves: a role has no end,
// so only what the caller has for good counts (TMS-12).
func lastingGrantor(ctx context.Context, q *db.Queries, scope orgctx.Scope, user int64) (grantor, error) {
	if scope.Has(rbac.PermTenantWorkAdmin) {
		return grantor{admin: true}, nil
	}
	held, err := authz.HoldingUntil(ctx, q, scope.ID, user, time.Time{})
	return grantor{held: held}, err
}

func departmentObject(id int64) authz.Object {
	return authz.Object{Type: authz.TypeDepartment, ID: id}
}

// readable checks that the caller may see the custom roles of a department.
func (s *Roles) readable(ctx context.Context, scope orgctx.Scope, user, department int64) error {
	if scope.Has(rbac.PermTenantWorkAdmin) {
		return nil
	}
	ok, err := s.access.Check(ctx, scope.ID, authz.User(user), authz.CanManageRoles, departmentObject(department))
	if err == nil && !ok {
		err = model.ErrRolesForbidden
	}
	return err
}

func department(ctx context.Context, q *db.Queries, org int64, id uuid.UUID) (int64, error) {
	d, err := unitID(ctx, q, org, authz.TypeDepartment, id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrScopeNotFound
	}
	return d, err
}

// ListCustom returns the custom roles of a department by name.
func (s *Roles) ListCustom(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID, limit, offset int32) ([]model.CustomRole, int64, error) {
	dept, err := department(ctx, s.q, scope.ID, id)
	if err != nil {
		return nil, 0, err
	}
	if err := s.readable(ctx, scope, user, dept); err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListWorkRoles(ctx, db.ListWorkRolesParams{OrganizationID: scope.ID, DepartmentID: dept, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkRoles(ctx, db.CountWorkRolesParams{OrganizationID: scope.ID, DepartmentID: dept})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.CustomRole, 0, len(rows))
	for _, r := range rows {
		out = append(out, toCustomRole(db.ViewWorkRoleRow(r)))
	}
	return out, total, nil
}

// CustomMeta lists the permissions and whether the caller may put them into a
// role of the department.
func (s *Roles) CustomMeta(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID) (model.CustomRoleMeta, error) {
	out := model.CustomRoleMeta{Permissions: []model.CustomRolePermission{}}
	dept, err := department(ctx, s.q, scope.ID, id)
	if err != nil {
		return out, err
	}
	if err := s.readable(ctx, scope, user, dept); err != nil {
		return out, err
	}
	may, err := lastingGrantor(ctx, s.q, scope, user)
	if err != nil {
		return out, err
	}
	object := departmentObject(dept)
	creates := may.has(authz.CanManageRoles, object)
	for _, p := range authz.Permissions() {
		out.Permissions = append(out.Permissions, model.CustomRolePermission{Key: p, Allowed: creates && may.has(authz.PermissionRelation(p), object)})
	}
	return out, nil
}

// GetCustom returns one custom role.
func (s *Roles) GetCustom(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID) (model.CustomRole, error) {
	r, err := s.q.GetWorkRole(ctx, db.GetWorkRoleParams{OrganizationID: scope.ID, Uuid: id})
	if err != nil {
		return model.CustomRole{}, roleNotFound(err)
	}
	if err := s.readable(ctx, scope, user, r.DepartmentID); err != nil {
		return model.CustomRole{}, err
	}
	return viewCustom(ctx, s.q, scope.ID, r.ID)
}

// CreateCustom adds a role to a department. The caller needs can_manage_roles
// there and every permission of the role, both for good.
func (s *Roles) CreateCustom(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID, in model.CustomRoleInput) (model.CustomRole, error) {
	var out model.CustomRole
	if in.Name == nil {
		return out, invalid("name", "required", "name is required")
	}
	if in.Permissions == nil {
		return out, invalid("permissions", "required", "permissions is required")
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		dept, err := department(ctx, q, scope.ID, id)
		if err != nil {
			return err
		}
		may, err := lastingGrantor(ctx, q, scope, user)
		if err != nil {
			return err
		}
		if !may.has(authz.CanManageRoles, departmentObject(dept)) {
			return model.ErrRolesForbidden
		}
		next := db.WorkRole{}
		if _, err := applyCustom(&next, in, may, departmentObject(dept)); err != nil {
			return err
		}
		r, err := q.CreateWorkRole(ctx, db.CreateWorkRoleParams{
			OrganizationID: scope.ID, DepartmentID: dept, Name: next.Name, Description: next.Description,
			Permissions: next.Permissions, CreatedBy: pgtype.Int8{Int64: user, Valid: true},
		})
		if err != nil {
			return roleNameTaken(err)
		}
		if err := enqueueCustom(ctx, q, events.WorkCustomRoleCreated, scope.ID, user, r); err != nil {
			return err
		}
		if out, err = viewCustom(ctx, q, scope.ID, r.ID); err != nil {
			return err
		}
		return auditCustom(ctx, q, scope.ID, user, r, "created", map[string]any{"department_uuid": id.String(), "permissions": r.Permissions})
	})
	return out, err
}

// UpdateCustom changes a role and with it what everybody who has it can do. So
// the caller needs the old and the new permissions on the department and
// wherever the role is given: a team may have moved to another department since.
// It reports whether anything changed.
func (s *Roles) UpdateCustom(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID, in model.CustomRoleInput) (model.CustomRole, bool, error) {
	var out model.CustomRole
	changed := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		r, may, objects, err := lockCustom(ctx, q, scope, user, id)
		if err != nil {
			return err
		}
		fields, err := applyCustom(&r, in, may, objects...)
		if err != nil {
			return err
		}
		if len(fields) > 0 {
			if r, err = q.UpdateWorkRole(ctx, db.UpdateWorkRoleParams{
				OrganizationID: scope.ID, ID: r.ID, Name: r.Name, Description: r.Description, Permissions: r.Permissions,
			}); err != nil {
				return roleNameTaken(err)
			}
			if err := enqueueCustom(ctx, q, events.WorkCustomRoleUpdated, scope.ID, user, r, fields...); err != nil {
				return err
			}
			changed = true
		}
		if out, err = viewCustom(ctx, q, scope.ID, r.ID); err != nil || !changed {
			return err
		}
		return auditCustom(ctx, q, scope.ID, user, r, "updated", map[string]any{"permissions": r.Permissions})
	})
	return out, changed && err == nil, err
}

// DeleteCustom removes a role nobody has.
func (s *Roles) DeleteCustom(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		r, _, objects, err := lockCustom(ctx, q, scope, user, id)
		if err != nil {
			return err
		}
		if len(objects) > 1 {
			return model.ErrRoleInUse
		}
		if err := q.DeleteWorkRole(ctx, db.DeleteWorkRoleParams{OrganizationID: scope.ID, ID: r.ID}); err != nil {
			return err
		}
		if err := enqueueCustom(ctx, q, events.WorkCustomRoleDeleted, scope.ID, user, r); err != nil {
			return err
		}
		return auditCustom(ctx, q, scope.ID, user, r, "deleted", nil)
	})
}

// lockCustom locks a role the caller may change. objects are its department
// and then every place where it is given.
func lockCustom(ctx context.Context, q *db.Queries, scope orgctx.Scope, user int64, id uuid.UUID) (r db.WorkRole, may grantor, objects []authz.Object, err error) {
	if r, err = q.LockWorkRole(ctx, db.LockWorkRoleParams{OrganizationID: scope.ID, Uuid: id}); err != nil {
		return r, may, nil, roleNotFound(err)
	}
	objects = []authz.Object{departmentObject(r.DepartmentID)}
	rows, err := q.WorkRoleObjects(ctx, db.WorkRoleObjectsParams{OrganizationID: scope.ID, RoleID: r.ID})
	if err != nil {
		return r, may, nil, err
	}
	for _, o := range rows {
		objects = append(objects, authz.Object{Type: o.ObjectType, ID: o.ObjectID})
	}
	if may, err = lastingGrantor(ctx, q, scope, user); err != nil {
		return r, may, nil, err
	}
	if !may.has(authz.CanManageRoles, objects[0]) || !may.hasPermissions(r.Permissions, objects...) {
		return r, may, nil, model.ErrRolesForbidden
	}
	return r, may, objects, nil
}

// applyCustom validates the input, writes it to r and returns the changed
// fields. A permission the caller does not have on all objects is refused.
func applyCustom(r *db.WorkRole, in model.CustomRoleInput, may grantor, objects ...authz.Object) ([]string, error) {
	changed := []string{}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if n := utf8.RuneCountInString(name); n == 0 || n > maxRoleName {
			return nil, invalid("name", "invalid", fmt.Sprintf("1-%d characters", maxRoleName))
		}
		if name != r.Name {
			r.Name, changed = name, append(changed, "name")
		}
	}
	if in.Description != nil {
		description := strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(description) > maxRoleDescription {
			return nil, invalid("description", "too_long", fmt.Sprintf("at most %d characters", maxRoleDescription))
		}
		if description != r.Description {
			r.Description, changed = description, append(changed, "description")
		}
	}
	if in.Permissions != nil {
		for i, p := range *in.Permissions {
			field := fmt.Sprintf("permissions.%d", i)
			relation := authz.PermissionRelation(p)
			if relation == "" {
				return nil, invalid(field, "unknown", "one of "+strings.Join(authz.Permissions(), ", "))
			}
			if !may.has(relation, objects...) {
				return nil, invalid(field, "forbidden", "you do not have the permission "+p+" yourself")
			}
		}
		// In the fixed order, without repeats.
		next := []string{}
		for _, p := range authz.Permissions() {
			if p == authz.PermissionView || slices.Contains(*in.Permissions, p) {
				next = append(next, p)
			}
		}
		if !slices.Equal(next, r.Permissions) {
			r.Permissions, changed = next, append(changed, "permissions")
		}
	}
	return changed, nil
}

func viewCustom(ctx context.Context, q *db.Queries, org, id int64) (model.CustomRole, error) {
	r, err := q.ViewWorkRole(ctx, db.ViewWorkRoleParams{OrganizationID: org, ID: id})
	return toCustomRole(r), err
}

func toCustomRole(r db.ViewWorkRoleRow) model.CustomRole {
	return model.CustomRole{
		UUID: r.Uuid, DepartmentUUID: r.DepartmentUuid, Name: r.Name, Description: r.Description, Permissions: r.Permissions,
		AssignmentCount: r.AssignmentCount, Version: r.Version, CreatedAt: r.CreatedAt.Time.UTC(), UpdatedAt: r.UpdatedAt.Time.UTC(),
	}
}

func enqueueCustom(ctx context.Context, q *db.Queries, name string, org, user int64, r db.WorkRole, changed ...string) error {
	ev, err := events.NewDomain(name, org, events.WorkPayload{EntityUUID: r.Uuid, ChangedFields: changed})
	if err != nil {
		return err
	}
	return outbox.EnqueueQueries(ctx, q, ev.WithActor(user).WithEntity("work_role", &r.ID, &r.Uuid))
}

func auditCustom(ctx context.Context, q *db.Queries, org, user int64, r db.WorkRole, action string, payload map[string]any) error {
	return audit.Append(ctx, q, org, audit.Entry{
		Actor: audit.User(user), Action: model.CustomRoles + "." + action, Resource: model.CustomRoles, ResourceUUID: r.Uuid, Payload: payload,
	})
}

func roleNotFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrRoleNotFound
	}
	return err
}

func roleNameTaken(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "uq_work_roles_name" {
		return model.ErrRoleNameTaken
	}
	return err
}
