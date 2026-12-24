// Package authztemp lets work admins open projects while there is no screen to
// name department managers (the roles API is in TMS-8). It gives nothing they
// could not give themselves with that API.
//
// TODO(TMS-14): delete this package and pass the authz service itself.
package authztemp

import (
	"context"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
)

// Checker is the real check plus one rule: a work admin of the organization in
// the request manages its departments, so may open projects there. The caller vouches that the department
// belongs to the organization. The rule holds only for the signed-in user and
// is not part of ListObjects.
type Checker struct {
	authz.Checker
}

// New wraps the real check.
func New(check authz.Checker) Checker {
	return Checker{Checker: check}
}

// Check implements authz.Checker.
func (c Checker) Check(ctx context.Context, orgID int64, subject authz.Subject, relation string, object authz.Object) (bool, error) {
	ok, err := c.Checker.Check(ctx, orgID, subject, relation, object)
	return ok || (err == nil && workAdmin(ctx, orgID, subject, relation, object)), err
}

// CheckUntil implements authz.Checker. The permission has no end.
func (c Checker) CheckUntil(ctx context.Context, orgID int64, subject authz.Subject, relation string, object authz.Object, until time.Time) (bool, error) {
	ok, err := c.Checker.CheckUntil(ctx, orgID, subject, relation, object, until)
	return ok || (err == nil && workAdmin(ctx, orgID, subject, relation, object)), err
}

// workAdmin is the extra rule.
func workAdmin(ctx context.Context, orgID int64, subject authz.Subject, relation string, object authz.Object) bool {
	if (relation != authz.CanManage && relation != authz.CanCreateProjects) || object.Type != authz.TypeDepartment {
		return false
	}
	scope, inOrg := orgctx.From(ctx)
	principal, signedIn := authctx.PrincipalFrom(ctx)
	return inOrg && signedIn && subject == authz.User(principal.UserInternal) &&
		scope.ID == orgID && scope.Has(rbac.PermTenantWorkAdmin)
}
