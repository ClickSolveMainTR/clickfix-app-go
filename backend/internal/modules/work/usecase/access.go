package usecase

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Access explains who can see what (TMS-14). It only reads.
type Access struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	access *authz.Service
}

// NewAccess builds the use case.
func NewAccess(pool *pgxpool.Pool, q *db.Queries, access *authz.Service) *Access {
	return &Access{pool: pool, q: q, access: access}
}

// May tells the screens what to offer: opening projects needs access for good,
// as in Projects.Create; managing roles counts while it lasts.
func (s *Access) May(ctx context.Context, scope orgctx.Scope, user int64) (createProjects, manageRoles bool, err error) {
	lasting, err := authz.HoldingUntil(ctx, s.q, scope.ID, user, time.Time{})
	if err != nil {
		return false, false, err
	}
	createProjects = lasting.Any(authz.CanCreateProjects, authz.TypeDepartment)
	if scope.Has(rbac.PermTenantWorkAdmin) {
		return createProjects, true, nil
	}
	now, err := authz.Holding(ctx, s.q, scope.ID, user)
	for _, typ := range []string{authz.TypeOrganization, authz.TypeDepartment, authz.TypeTeam} {
		manageRoles = manageRoles || now.Any(authz.CanManageRoles, typ)
	}
	return createProjects, manageRoles, err
}

// NeedsDepartment tells whether the organization has no department yet.
// Projects always belong to a department, so without one nobody may open a
// project, whatever role they hold (CF-291).
func (s *Access) NeedsDepartment(ctx context.Context, org int64) (bool, error) {
	n, err := s.q.CountDepartments(ctx, db.CountDepartmentsParams{OrganizationID: org})
	return n == 0, err
}

// Member returns the projects a person can view and why. Everybody may ask
// about themselves, tenant.work.admin about anybody. A private project the
// caller cannot view is left out, of the total too.
func (s *Access) Member(ctx context.Context, scope orgctx.Scope, user int64, self bool, member uuid.UUID, f model.AccessFilter) (model.AccessPage, error) {
	if !self && !scope.Has(rbac.PermTenantWorkAdmin) {
		return model.AccessPage{}, model.ErrAccessForbidden
	}
	return s.page(ctx, scope.ID, member, f, func(ids []int64) ([]int64, error) {
		if self {
			return ids, nil
		}
		return s.withoutHidden(ctx, scope.ID, user, ids)
	})
}

// page explains the projects of a person that visible leaves.
func (s *Access) page(ctx context.Context, org int64, member uuid.UUID, f model.AccessFilter, visible func(ids []int64) ([]int64, error)) (model.AccessPage, error) {
	m, err := s.q.WorkAccessMember(ctx, db.WorkAccessMemberParams{OrganizationID: org, UserUuid: member})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.AccessPage{}, model.ErrPersonNotFound
	}
	if err != nil {
		return model.AccessPage{}, err
	}
	out := model.AccessPage{Items: []model.ProjectAccess{}, HasModuleAccess: m.HasModuleAccess}
	why, err := s.access.Explain(ctx, org, m.UserID)
	if err != nil {
		return out, err
	}
	ids, err := visible(why.Projects())
	if err != nil {
		return out, err
	}
	search := strings.TrimSpace(f.Q)
	if out.Total, err = s.q.CountWorkProjects(ctx, db.CountWorkProjectsParams{OrganizationID: org, Ids: ids, Archived: f.Archived, Search: search}); err != nil {
		return out, err
	}
	rows, err := s.q.ListWorkProjects(ctx, db.ListWorkProjectsParams{
		OrganizationID: org, Ids: ids, Archived: f.Archived, Search: search, LimitCount: f.Limit, OffsetCount: f.Offset,
	})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.Items = append(out.Items, projectAccess(r, why))
	}
	return out, nil
}

// withoutHidden drops the private projects the user cannot view.
func (s *Access) withoutHidden(ctx context.Context, org, user int64, ids []int64) ([]int64, error) {
	hidden, err := s.q.WorkPrivateProjectIDs(ctx, db.WorkPrivateProjectIDsParams{OrganizationID: org, Ids: ids})
	if err != nil || len(hidden) == 0 {
		return ids, err
	}
	mine, err := s.access.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return nil, err
	}
	out := []int64{}
	for _, id := range ids {
		if !slices.Contains(hidden, id) || slices.Contains(mine, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func projectAccess(r db.ListWorkProjectsRow, why *authz.Explanation) model.ProjectAccess {
	out := model.ProjectAccess{Project: toProject(r), Level: "view", Reasons: []model.AccessReason{}}
	switch {
	case why.Has(authz.CanManage, object(r.ID)):
		out.Level = "manage"
	case why.Has(authz.CanEdit, object(r.ID)):
		out.Level = "edit"
	}
	for _, reason := range why.Reasons(r.ID) {
		item := model.AccessReason{Kind: reason.Kind, Role: reason.Role, Scope: accessRef(reason.Scope), Subject: accessRef(reason.Subject)}
		if reason.CustomRole != nil {
			item.CustomRole = &model.CustomRoleRef{UUID: reason.CustomRole.UUID, Name: reason.CustomRole.Name}
		}
		if !reason.ExpiresAt.IsZero() {
			expires := reason.ExpiresAt.UTC()
			item.ExpiresAt = &expires
		}
		out.Reasons = append(out.Reasons, item)
	}
	return out
}

func accessRef(n *authz.Named) *model.AccessRef {
	if n == nil {
		return nil
	}
	return &model.AccessRef{Type: n.Type, UUID: n.UUID, Name: n.Name}
}
