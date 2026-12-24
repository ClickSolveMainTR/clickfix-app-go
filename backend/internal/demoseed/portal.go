package demoseed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// seedPortalAccounts gives the first two people of two companies a portal
// account (TMS-44): the first reaches all requests, the second their own. The
// addresses are example.com ones, so a code only shows up in Mailhog.
func (s *seeder) seedPortalAccounts(ctx context.Context) error {
	for _, c := range s.companies[:2] {
		for i, role := range []string{model.PortalRoleAll, model.PortalRoleOwn} {
			contact := c.contacts[i]
			row, err := s.q.CreateWorkPortalAccount(ctx, db.CreateWorkPortalAccountParams{
				OrganizationID: s.org.ID, ContactID: contact.ID, Email: contact.Email.String, Role: role,
			})
			if err != nil {
				return err
			}
			s.portalAccounts = append(s.portalAccounts, row)
		}
	}
	return nil
}

// seedProjectCustomers puts the portal accounts on the customer portal project
// and leaves one invitation open and one expired (TMS-45). Nobody has the
// links; "send again" mails a new one.
func (s *seeder) seedProjectCustomers(ctx context.Context) error {
	project := s.projects["MP"]
	add := func(email, role string, expires time.Duration) (db.WorkProjectCustomer, error) {
		sum := sha256.Sum256([]byte(uuid.NewString()))
		return s.q.CreateWorkProjectCustomer(ctx, db.CreateWorkProjectCustomerParams{
			OrganizationID: s.org.ID, ProjectID: project.ID, Email: email, Role: role, TokenHash: hex.EncodeToString(sum[:]),
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(expires), Valid: true}, InvitedBy: project.CreatedBy,
		})
	}
	for _, a := range s.portalAccounts {
		row, err := add(a.Email, a.Role, 7*24*time.Hour)
		if err != nil {
			return err
		}
		if err := s.q.AcceptWorkPortalInvitation(ctx, db.AcceptWorkPortalInvitationParams{
			OrganizationID: s.org.ID, ID: row.ID, AccountID: pgtype.Int8{Int64: a.ID, Valid: true},
		}); err != nil {
			return err
		}
	}
	if _, err := add("davet.bekleyen@example.com", model.PortalRoleOwn, 5*24*time.Hour); err != nil {
		return err
	}
	_, err := add("suresi.gecen@example.com", model.PortalRoleOwn, -24*time.Hour)
	return err
}
