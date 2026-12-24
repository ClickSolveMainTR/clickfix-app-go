package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
)

// ErrMembersForbidden: the team or department carries work management access,
// so changing who is in it would hand that access out.
var ErrMembersForbidden = errors.New("the members have work management access; this needs permanent can_manage on the team or department and on everything they have access to, or tenant.work.admin")

var parsedModel = sync.OnceValues(func() (model, error) { return parseModel(modelSource) })

// MayAddMembers guards putting people into a team or department (TMS-8). When
// a role is given to the members of the team, a team above it or its
// department, the caller must manage the object and everything those roles are
// on, so nobody hands out, or takes by joining, access they do not manage. A
// role on the whole organization leaves it to the owner and tenant.work.admin,
// who may always do it. Otherwise the answer is ErrMembersForbidden. The
// routes' own permissions still apply.
//
// q is the transaction of the change; the caller comes from the context, and a
// context without one is refused.
func MayAddMembers(ctx context.Context, q *db.Queries, orgID int64, object Object) error {
	arg := db.WorkMemberRoleObjectsParams{OrganizationID: orgID}
	switch object.Type {
	case TypeTeam:
		arg.TeamID = object.ID
	case TypeDepartment:
		arg.DepartmentID = object.ID
	default:
		return fmt.Errorf("%w: %s has no members", ErrInvalid, object.Type)
	}
	rows, err := q.WorkMemberRoleObjects(ctx, arg)
	if err != nil || len(rows) == 0 {
		return err
	}
	objects := []Object{object}
	for _, r := range rows {
		objects = append(objects, Object{Type: r.ObjectType, ID: r.ObjectID})
	}
	return requireManager(ctx, q, orgID, objects...)
}

// MayMoveTeam guards moving a team with its sub-teams: the managers of the new
// place could fill it with people. Ask before the move, and MayAddMembers for
// the new place.
func MayMoveTeam(ctx context.Context, q *db.Queries, orgID, teamID int64) error {
	carries, err := q.WorkBranchCarriesAccess(ctx, db.WorkBranchCarriesAccessParams{OrganizationID: orgID, TeamID: teamID})
	if err != nil || !carries {
		return err
	}
	return requireManager(ctx, q, orgID, Object{Type: TypeTeam, ID: teamID})
}

// requireManager checks that the caller manages all the objects for good: a
// membership has no end, so a temporary manager cannot give one (TMS-12).
func requireManager(ctx context.Context, q *db.Queries, orgID int64, objects ...Object) error {
	scope, ok := orgctx.From(ctx)
	if !ok || scope.ID != orgID {
		return ErrMembersForbidden
	}
	if slices.Contains(scope.MemberRoles, orgctx.RoleOwner) || scope.Has(rbac.PermTenantWorkAdmin) {
		return nil
	}
	p, ok := authctx.PrincipalFrom(ctx)
	if !ok || !scope.Has(rbac.PermTenantWorkAccess) {
		return ErrMembersForbidden
	}
	m, err := parsedModel()
	if err != nil {
		return err
	}
	all, err := m.reach(ctx, User(p.UserInternal), tupleReader(q, orgID, forGood))
	if err != nil {
		return err
	}
	for _, o := range objects {
		if o.Type == TypeOrganization || !slices.Contains(all[reachKey(o.Type, CanManage)], o.ID) {
			return ErrMembersForbidden
		}
	}
	return nil
}
