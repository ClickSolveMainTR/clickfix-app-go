package demoseed

import (
	"context"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
)

// seedPortalAccounts gives the first two people of two companies a portal
// account (TMS-44): the first reaches all requests, the second their own. The
// addresses are example.com ones, so a code only shows up in Mailhog.
func (s *seeder) seedPortalAccounts(ctx context.Context) error {
	for _, c := range s.companies[:2] {
		for i, role := range []string{model.PortalRoleAll, model.PortalRoleOwn} {
			contact := c.contacts[i]
			if _, err := s.q.CreateWorkPortalAccount(ctx, db.CreateWorkPortalAccountParams{
				OrganizationID: s.org.ID, ContactID: contact.ID, Email: contact.Email.String, Role: role,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}
