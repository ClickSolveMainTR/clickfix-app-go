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
// team (TMS-8). Project roles belong to the projects module.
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
	object, err := s.manage(ctx, scope, user, typ, id, s.access.Check)
	if err != nil {
		return nil, 0, err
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
		out = append(out, model.RoleAssignment{
			Role: r.Relation, CreatedAt: r.CreatedAt.Time.UTC(), StartsAt: timePtr(r.StartsAt), ExpiresAt: timePtr(r.ExpiresAt),
			Subject: model.RoleSubject{Type: r.SubjectType, UUID: r.SubjectUuid, Name: r.SubjectName, MemberCount: r.MemberCount},
		})
	}
	return out, total, nil
}

// Grant gives a role, with an end when temporary is set. It reports false when
// the role was already permanent. The caller must manage the scope for at least
// as long as the role lasts, so a temporary manager gives no permanent access.
func (s *Roles) Grant(ctx context.Context, scope orgctx.Scope, user int64, ref model.RoleRef, temporary *model.Temporary) (authz.Window, bool, error) {
	w, err := accessWindow(ctx, s.q, temporary)
	if err != nil {
		return w, false, err
	}
	lasts := func(ctx context.Context, org int64, subject authz.Subject, relation string, object authz.Object) (bool, error) {
		return s.access.CheckUntil(ctx, org, subject, relation, object, w.ExpiresAt)
	}
	changed, err := s.change(ctx, scope, user, ref, w, events.WorkRoleGranted, lasts, func(q *db.Queries, t authz.Tuple) (bool, error) {
		given, err := s.access.Grant(ctx, q, scope.ID, t, w)
		if err == nil && !given && !w.Permanent() {
			err = model.ErrPermanentAccess
		}
		return given, err
	})
	return w, changed, err
}

// Revoke takes a role away. It reports false when it was not given.
func (s *Roles) Revoke(ctx context.Context, scope orgctx.Scope, user int64, ref model.RoleRef) (bool, error) {
	return s.change(ctx, scope, user, ref, authz.Window{}, events.WorkRoleRevoked, s.access.Check, func(q *db.Queries, t authz.Tuple) (bool, error) {
		n, err := s.access.Change(ctx, q, scope.ID, nil, []authz.Tuple{t})
		return n > 0, err
	})
}

// checkFunc is authz Check, or a stricter one.
type checkFunc func(ctx context.Context, org int64, subject authz.Subject, relation string, object authz.Object) (bool, error)

// change writes a role and, when something changed, its event and its audit
// entry in one transaction.
func (s *Roles) change(ctx context.Context, scope orgctx.Scope, user int64, ref model.RoleRef, w authz.Window, event string, check checkFunc, write func(q *db.Queries, t authz.Tuple) (bool, error)) (bool, error) {
	if !slices.Contains([]string{authz.Viewer, authz.Editor, authz.Manager}, ref.Role) {
		return false, model.ErrRoleNotFound
	}
	object, err := s.manage(ctx, scope, user, ref.Scope, ref.ScopeUUID, check)
	if err != nil {
		return false, err
	}
	subject, err := s.subject(ctx, scope.ID, ref.Subject, ref.SubjectUUID)
	if err != nil {
		return false, err
	}
	changed := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		ok, err := write(q, authz.Tuple{Object: object, Relation: ref.Role, Subject: subject})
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

// manage resolves a scope and checks that the caller may give roles on it: a
// work manager there or above, or tenant.work.admin. The permission lets its
// holder give roles, but opens no project by itself.
func (s *Roles) manage(ctx context.Context, scope orgctx.Scope, user int64, typ string, id uuid.UUID, check checkFunc) (authz.Object, error) {
	object := authz.Object{Type: typ}
	var err error
	switch typ {
	case authz.TypeOrganization:
		if id != scope.UUID {
			return object, model.ErrScopeNotFound
		}
		object.ID = scope.ID
	case authz.TypeDepartment, authz.TypeTeam:
		object.ID, err = s.unitID(ctx, scope.ID, typ, id)
	default:
		return object, model.ErrScopeNotFound
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return object, model.ErrScopeNotFound
	}
	if err != nil || scope.Has(rbac.PermTenantWorkAdmin) {
		return object, err
	}
	ok, err := check(ctx, scope.ID, authz.User(user), authz.CanManage, object)
	if err == nil && !ok {
		err = model.ErrRolesForbidden
	}
	return object, err
}

func (s *Roles) subject(ctx context.Context, org int64, typ string, id uuid.UUID) (authz.Subject, error) {
	subject := authz.Subject{Type: typ}
	var err error
	switch typ {
	case authz.TypeUser:
		subject.ID, err = s.q.GetOrganizationMemberUserID(ctx, db.GetOrganizationMemberUserIDParams{OrganizationID: org, UserUuid: id})
	case authz.TypeDepartment, authz.TypeTeam:
		subject.Relation = authz.Member
		subject.ID, err = s.unitID(ctx, org, typ, id)
	default:
		return subject, model.ErrSubjectNotFound
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return subject, model.ErrSubjectNotFound
	}
	return subject, err
}

// unitID returns the internal id of a department or team.
func (s *Roles) unitID(ctx context.Context, org int64, typ string, id uuid.UUID) (int64, error) {
	if typ == authz.TypeTeam {
		t, err := s.q.GetTeamByUUID(ctx, db.GetTeamByUUIDParams{OrganizationID: org, Uuid: id})
		return t.ID, err
	}
	d, err := s.q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: id})
	return d.ID, err
}
