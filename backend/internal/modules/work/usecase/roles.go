package usecase

import (
	"context"
	"errors"
	"slices"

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
	"github.com/jackc/pgx/v5/pgxpool"
)

// Roles gives and takes the system roles on an organization, department or
// team (TMS-8) and the custom roles of departments (TMS-9). Project roles belong to the projects module.
type Roles struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	access *authz.Service
}

// NewRoles builds the role use case.
func NewRoles(pool *pgxpool.Pool, q *db.Queries, access *authz.Service) *Roles {
	return &Roles{pool: pool, q: q, access: access}
}

// List returns the roles given directly on a scope; roles inherited from a
// scope above are not repeated.
func (s *Roles) List(ctx context.Context, scope orgctx.Scope, user int64, typ string, id uuid.UUID, limit, offset int32) ([]model.RoleAssignment, int64, error) {
	object, err := scopeObject(ctx, s.q, scope, typ, id)
	if err != nil {
		return nil, 0, err
	}
	// The permission lets its holder give roles, but opens no project by itself.
	if !scope.Has(rbac.PermTenantWorkAdmin) {
		ok, err := s.access.Check(ctx, scope.ID, authz.User(user), authz.CanManageRoles, object)
		if err != nil {
			return nil, 0, err
		}
		if !ok {
			return nil, 0, model.ErrRolesForbidden
		}
	}
	rows, err := s.q.WorkListRoles(ctx, db.WorkListRolesParams{OrganizationID: scope.ID, ObjectType: object.Type, ObjectID: object.ID, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.WorkCountRoles(ctx, db.WorkCountRolesParams{OrganizationID: scope.ID, ObjectType: object.Type, ObjectID: object.ID})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.RoleAssignment, 0, len(rows))
	for _, r := range rows {
		var custom *model.CustomRoleRef
		if r.RoleUuid.Valid {
			custom = &model.CustomRoleRef{UUID: r.RoleUuid.Bytes, Name: r.RoleName.String}
		}
		out = append(out, model.RoleAssignment{
			Role: r.Relation, CustomRole: custom, CreatedAt: r.CreatedAt.Time.UTC(), StartsAt: timePtr(r.StartsAt), ExpiresAt: timePtr(r.ExpiresAt),
			Subject: model.RoleSubject{Type: r.SubjectType, UUID: r.SubjectUuid, Name: r.SubjectName, MemberCount: r.MemberCount},
		})
	}
	return out, total, nil
}

// Grant gives a role, with an end when temporary is set. It reports false when
// the role was already permanent. The caller needs everything the role gives
// for at least as long as it lasts, so a temporary manager gives no permanent
// access.
func (s *Roles) Grant(ctx context.Context, scope orgctx.Scope, user int64, ref model.RoleRef, temporary *model.Temporary) (authz.Window, bool, error) {
	w, err := accessWindow(ctx, s.q, temporary)
	if err != nil {
		return w, false, err
	}
	hold := func(q *db.Queries) (authz.Held, error) {
		return authz.HoldingUntil(ctx, q, scope.ID, user, w.ExpiresAt)
	}
	changed, err := s.change(ctx, scope, user, ref, w, events.WorkRoleGranted, hold, func(q *db.Queries, t authz.Tuple) (bool, error) {
		given, err := s.access.Grant(ctx, q, scope.ID, t, w)
		if err == nil && !given && !w.Permanent() {
			err = model.ErrPermanentAccess
		}
		return given, err
	})
	return w, changed, err
}

// Revoke takes a role away. It reports false when it was not given. The caller
// needs everything the role gives.
func (s *Roles) Revoke(ctx context.Context, scope orgctx.Scope, user int64, ref model.RoleRef) (bool, error) {
	hold := func(q *db.Queries) (authz.Held, error) { return authz.Holding(ctx, q, scope.ID, user) }
	return s.change(ctx, scope, user, ref, authz.Window{}, events.WorkRoleRevoked, hold, func(q *db.Queries, t authz.Tuple) (bool, error) {
		n, err := s.access.Change(ctx, q, scope.ID, nil, []authz.Tuple{t})
		return n > 0, err
	})
}

// change writes a role and, when something changed, its event and its audit
// entry in one transaction. hold reads what the caller has.
func (s *Roles) change(ctx context.Context, scope orgctx.Scope, user int64, ref model.RoleRef, w authz.Window, event string, hold func(q *db.Queries) (authz.Held, error), write func(q *db.Queries, t authz.Tuple) (bool, error)) (bool, error) {
	custom, err := uuid.Parse(ref.Role)
	isCustom := err == nil
	if !isCustom && authz.RoleRelation(ref.Role) == "" {
		return false, model.ErrRoleNotFound
	}
	changed := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		object, err := scopeObject(ctx, q, scope, ref.Scope, ref.ScopeUUID)
		if err != nil {
			return err
		}
		// The role first: its permissions must not change after the check.
		t := authz.Tuple{Object: object, Relation: ref.Role}
		needs := []string{authz.RoleRelation(ref.Role)}
		missing := error(nil)
		if isCustom {
			var r db.WorkRole
			r, needs, missing = customRole(ctx, q, scope.ID, custom, object, event == events.WorkRoleGranted)
			if missing != nil && !errors.Is(missing, model.ErrRoleNotFound) {
				return missing
			}
			t.Relation, t.Role = authz.Custom, r.ID
		}
		may := grantor{admin: scope.Has(rbac.PermTenantWorkAdmin)}
		if !may.admin {
			if may.held, err = hold(q); err != nil {
				return err
			}
		}
		if !may.has(authz.CanManageRoles, object) {
			return model.ErrRolesForbidden
		}
		if missing != nil {
			return missing
		}
		if slices.ContainsFunc(needs, func(relation string) bool { return !may.has(relation, object) }) {
			return model.ErrRolesForbidden
		}
		if t.Subject, err = subject(ctx, q, scope.ID, ref.Subject, ref.SubjectUUID); err != nil {
			return err
		}
		ok, err := write(q, t)
		if err != nil || !ok {
			return err
		}
		changed = true
		ev, err := events.NewDomain(event, scope.ID, events.WorkPayload{EntityUUID: ref.ScopeUUID, ChangedFields: []string{"roles"}})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity(object.Type, &object.ID, &ref.ScopeUUID).WithActor(user)); err != nil {
			return err
		}
		action := "work.roles.granted"
		if event == events.WorkRoleRevoked {
			action = "work.roles.revoked"
		}
		return audit.Append(ctx, q, scope.ID, audit.Entry{
			Actor: audit.User(user), Action: action, Resource: "work.roles", ResourceUUID: ref.ScopeUUID,
			Payload: WithWindow(map[string]any{"scope": ref.Scope, "role": ref.Role, "subject": ref.Subject, "subject_uuid": ref.SubjectUUID.String()}, w),
		})
	})
	return changed && err == nil, err
}

// customRole locks a custom role against changes and returns the relations it
// needs. A role is given only on its department and the teams in it; it can be
// taken away anywhere, because a team may have moved since.
func customRole(ctx context.Context, q *db.Queries, org int64, id uuid.UUID, object authz.Object, give bool) (db.WorkRole, []string, error) {
	if object.Type == authz.TypeOrganization {
		return db.WorkRole{}, nil, model.ErrRoleNotFound
	}
	r, err := q.ShareWorkRole(ctx, db.ShareWorkRoleParams{OrganizationID: org, Uuid: id})
	if err != nil {
		return r, nil, roleNotFound(err)
	}
	if give {
		in := object == departmentObject(r.DepartmentID)
		if object.Type == authz.TypeTeam {
			if in, err = q.WorkTeamInDepartment(ctx, db.WorkTeamInDepartmentParams{OrganizationID: org, TeamID: object.ID, DepartmentID: r.DepartmentID}); err != nil {
				return r, nil, err
			}
		}
		if !in {
			return r, nil, model.ErrRoleNotFound
		}
	}
	needs := []string{}
	for _, p := range r.Permissions {
		needs = append(needs, authz.PermissionRelation(p))
	}
	return r, needs, nil
}

// scopeObject resolves an organization, department or team.
func scopeObject(ctx context.Context, q *db.Queries, scope orgctx.Scope, typ string, id uuid.UUID) (authz.Object, error) {
	object := authz.Object{Type: typ}
	var err error
	switch typ {
	case authz.TypeOrganization:
		if id != scope.UUID {
			return object, model.ErrScopeNotFound
		}
		object.ID = scope.ID
	case authz.TypeDepartment, authz.TypeTeam:
		object.ID, err = unitID(ctx, q, scope.ID, typ, id)
	default:
		return object, model.ErrScopeNotFound
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return object, model.ErrScopeNotFound
	}
	return object, err
}

func subject(ctx context.Context, q *db.Queries, org int64, typ string, id uuid.UUID) (authz.Subject, error) {
	subject := authz.Subject{Type: typ}
	var err error
	switch typ {
	case authz.TypeUser:
		subject.ID, err = q.GetOrganizationMemberUserID(ctx, db.GetOrganizationMemberUserIDParams{OrganizationID: org, UserUuid: id})
	case authz.TypeDepartment, authz.TypeTeam:
		subject.Relation = authz.Member
		subject.ID, err = unitID(ctx, q, org, typ, id)
	default:
		return subject, model.ErrSubjectNotFound
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return subject, model.ErrSubjectNotFound
	}
	return subject, err
}

// unitID returns the internal id of a department or team.
func unitID(ctx context.Context, q *db.Queries, org int64, typ string, id uuid.UUID) (int64, error) {
	if typ == authz.TypeTeam {
		t, err := q.GetTeamByUUID(ctx, db.GetTeamByUUIDParams{OrganizationID: org, Uuid: id})
		return t.ID, err
	}
	d, err := q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: id})
	return d.ID, err
}
