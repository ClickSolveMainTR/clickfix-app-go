// Package usecase implements the work management use cases.
package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
)

// Service is the work management use case.
type Service struct {
	ent entitlement.Engine
}

// New builds a work Service with the given entitlement engine.
// A nil engine fails closed on Gate and Overview.
func New(ent entitlement.Engine) *Service {
	return &Service{ent: ent}
}

// Gate checks whether the organization has the 'work' feature enabled.
// Fails closed when the entitlement engine is nil.
func (s *Service) Gate(ctx context.Context, orgID int64) error {
	if s == nil {
		return &entitlement.Error{Code: entitlement.CodeFeatureRequired, Feature: model.Feature}
	}
	return entitlement.Require(ctx, s.ent, orgID, model.Feature)
}

// MayLeave guards leaving the organization, being removed from it and closing
// the account: the only permanent manager of a project with other members is replaced
// first (model.ErrManagerRequired). q is the transaction of the change. SCIM
// does not ask, since the directory has already decided; the organization
// owner then names the new manager. The same holds in the rare case that the
// other manager is demoted at the same moment. With the module off nobody
// could choose a manager, so nothing is refused.
func (s *Service) MayLeave(ctx context.Context, q *db.Queries, orgID, userID int64) error {
	unmanaged, err := q.WorkLeavesProjectsUnmanaged(ctx, db.WorkLeavesProjectsUnmanagedParams{OrganizationID: orgID, UserID: userID})
	if err != nil || !unmanaged {
		return err
	}
	if err := s.Gate(ctx, orgID); errors.Is(err, entitlement.ErrDenied) {
		return nil
	} else if err != nil {
		return err
	}
	return model.ErrManagerRequired
}

// Overview returns the work module overview for the current organization.
func (s *Service) Overview(ctx context.Context, scope orgctx.Scope) (model.Overview, error) {
	if err := s.Gate(ctx, scope.ID); err != nil {
		return model.Overview{}, err
	}
	return model.Overview{
		OrganizationUUID: scope.UUID,
		OrganizationSlug: scope.Slug,
		Module:           model.Feature,
		Enabled:          true,
	}, nil
}
