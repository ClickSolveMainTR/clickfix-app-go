package usecase

import (
	"context"
	"errors"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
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
	object, err := s.manage(ctx, scope, user, typ, id)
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
			Role: r.Relation, CreatedAt: r.CreatedAt.Time.UTC(),
			Subject: model.RoleSubject{Type: r.SubjectType, UUID: r.SubjectUuid, Name: r.SubjectName, MemberCount: r.MemberCount},
		})
	}
	return out, total, nil
}

// Grant gives a role. It reports false when it was already given.
func (s *Roles) Grant(ctx context.Context, scope orgctx.Scope, user int64, ref model.RoleRef) (bool, error) {
	return s.change(ctx, scope, user, ref, events.WorkRoleGranted, func(q *db.Queries, t authz.Tuple) (int64, error) {
		return s.access.Change(ctx, q, scope.ID, []authz.Tuple{t}, nil)
	})
}

// Revoke takes a role away. It reports false when it was not given.
func (s *Roles) Revoke(ctx context.Context, scope orgctx.Scope, user int64, ref model.RoleRef) (bool, error) {
	return s.change(ctx, scope, user, ref, events.WorkRoleRevoked, func(q *db.Queries, t authz.Tuple) (int64, error) {
		return s.access.Change(ctx, q, scope.ID, nil, []authz.Tuple{t})
	})
}

// change writes a role and, when something changed, its event in one
// transaction.
func (s *Roles) change(ctx context.Context, scope orgctx.Scope, user int64, ref model.RoleRef, event string, write func(q *db.Queries, t authz.Tuple) (int64, error)) (bool, error) {
	if !slices.Contains([]string{authz.Viewer, authz.Editor, authz.Manager}, ref.Role) {
		return false, model.ErrRoleNotFound
	}
	object, err := s.manage(ctx, scope, user, ref.Scope, ref.ScopeUUID)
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
		n, err := write(q, authz.Tuple{Object: object, Relation: ref.Role, Subject: subject})
		if err != nil || n == 0 {
			return err
		}
		changed = true
		ev, err := events.NewDomain(event, scope.ID, events.WorkPayload{EntityUUID: ref.ScopeUUID, ChangedFields: []string{"roles"}})
		if err != nil {
			return err
		}
		return outbox.EnqueueQueries(ctx, q, ev.WithEntity(object.Type, &object.ID, &ref.ScopeUUID).WithActor(user))
	})
	return changed && err == nil, err
}

// manage resolves a scope and checks that the caller may give roles on it: a
// work manager there or above, or tenant.work.admin. The permission lets its
// holder give roles, but opens no project by itself.
func (s *Roles) manage(ctx context.Context, scope orgctx.Scope, user int64, typ string, id uuid.UUID) (authz.Object, error) {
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
	ok, err := s.access.Check(ctx, scope.ID, authz.User(user), authz.CanManage, object)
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
