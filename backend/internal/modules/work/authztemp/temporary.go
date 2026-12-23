// Package authztemp is the stand-in for the real permission check of TMS-7.
// TODO(TMS-7): delete this package and wire the real implementation.
package authztemp

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/jackc/pgx/v5"
)

// Temporary answers from work_project_members until TMS-7 is merged. Anything
// it does not know is refused.
//
// TODO(TMS-8): roles inherited from departments and teams are not applied;
// only direct project members have access.
// TODO(TMS-10): privacy levels are not applied; every project behaves like a
// private one.
type Temporary struct {
	q *db.Queries
}

var (
	_ authz.Checker = (*Temporary)(nil)
	_ authz.Writer  = (*Temporary)(nil)
)

// New builds the temporary check.
func New(q *db.Queries) *Temporary {
	return &Temporary{q: q}
}

// grants lists the member roles that satisfy a relation.
var grants = map[string][]string{
	authz.CanView:   {authz.Viewer, authz.Editor, authz.Manager},
	authz.CanEdit:   {authz.Editor, authz.Manager},
	authz.CanManage: {authz.Manager},
}

func rolesFor(subject authz.Subject, relation string) ([]string, error) {
	if subject != authz.User(subject.ID) {
		return nil, fmt.Errorf("%w: cannot ask about %+v", authz.ErrInvalid, subject)
	}
	roles, ok := grants[relation]
	if !ok {
		return nil, fmt.Errorf("%w: cannot ask for %q", authz.ErrInvalid, relation)
	}
	return roles, nil
}

// Check implements authz.Checker.
func (t *Temporary) Check(ctx context.Context, orgID int64, subject authz.Subject, relation string, object authz.Object) (bool, error) {
	roles, err := rolesFor(subject, relation)
	if err != nil {
		return false, err
	}
	switch object.Type {
	case authz.TypeProject:
		role, err := t.q.GetWorkProjectMemberRole(ctx, db.GetWorkProjectMemberRoleParams{
			OrganizationID: orgID, ProjectID: object.ID, UserID: subject.ID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return err == nil && slices.Contains(roles, role), err
	case authz.TypeDepartment:
		// TODO(TMS-8): department managers. Until then only work admins of the
		// organization in the request have access, and only for themselves.
		scope, ok := orgctx.From(ctx)
		principal, signedIn := authctx.PrincipalFrom(ctx)
		return ok && signedIn && principal.UserInternal == subject.ID &&
			scope.ID == orgID && scope.Has(rbac.PermTenantWorkAdmin), nil
	}
	return false, nil
}

// ListObjects implements authz.Checker for projects; other types are empty.
func (t *Temporary) ListObjects(ctx context.Context, orgID int64, subject authz.Subject, relation, objectType string) ([]int64, error) {
	roles, err := rolesFor(subject, relation)
	if err != nil || objectType != authz.TypeProject {
		return []int64{}, err
	}
	return t.q.ListWorkProjectIDsByRole(ctx, db.ListWorkProjectIDsByRoleParams{OrganizationID: orgID, UserID: subject.ID, Roles: roles})
}

// Write does nothing: work_project_members already holds the membership.
func (t *Temporary) Write(context.Context, *db.Queries, int64, []authz.Tuple, []authz.Tuple) error {
	return nil
}

// DeleteObject does nothing: memberships are deleted with their project.
func (t *Temporary) DeleteObject(context.Context, *db.Queries, int64, authz.Object) error {
	return nil
}
