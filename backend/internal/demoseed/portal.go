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

// seedRequests makes the conversations of the first two companies requests of
// the customer portal project (TMS-46), so their portal accounts have some.
func (s *seeder) seedRequests(ctx context.Context) error {
	project := s.projects["MP"]
	sets, err := s.q.WorkConfigSets(ctx, db.WorkConfigSetsParams{OrganizationID: s.org.ID})
	if err != nil {
		return err
	}
	kinds := map[int64]string{}
	ids := make([]int64, 0, len(sets))
	for _, set := range sets {
		kinds[set.ID], ids = set.Kind, append(ids, set.ID)
	}
	rows, err := s.q.WorkConfigItems(ctx, db.WorkConfigItemsParams{OrganizationID: s.org.ID, SetIds: ids})
	if err != nil {
		return err
	}
	items := map[string][]int64{}
	for _, r := range rows {
		items[kinds[r.SetID]] = append(items[kinds[r.SetID]], r.ID)
	}
	statuses, categories := items[model.ConfigRequestStatus], items[model.ConfigRequestCategory]
	for i := range scenarios {
		for _, conv := range s.convByScn[i] {
			if conv.CompanyID.Int64 != s.companies[0].row.ID && conv.CompanyID.Int64 != s.companies[1].row.ID {
				continue
			}
			category := i8(categories[i%len(categories)])
			if err := s.q.SetWorkRequestProject(ctx, db.SetWorkRequestProjectParams{
				OrganizationID: s.org.ID, ConversationID: conv.ID, ProjectID: project.ID, CategoryID: category, LinkedBy: project.CreatedBy,
			}); err != nil {
				return err
			}
			// Somebody works on it: the second open status.
			if conv.Status == "open" && conv.AssigneeUserID.Valid {
				if err := s.q.UpdateWorkRequest(ctx, db.UpdateWorkRequestParams{
					OrganizationID: s.org.ID, ConversationID: conv.ID, StatusID: i8(statuses[1]), CategoryID: category,
				}); err != nil {
					return err
				}
			}
		}
	}
	// Two mails of other people wait for a decision (TMS-50).
	waiting := []string{model.WaitingUninvited, model.WaitingUnverified}
	for i := range scenarios {
		for _, conv := range s.convByScn[i] {
			if len(waiting) == 0 || conv.ChannelType != "email" || conv.Status != "open" ||
				conv.CompanyID.Int64 == s.companies[0].row.ID || conv.CompanyID.Int64 == s.companies[1].row.ID {
				continue
			}
			if err := s.q.AddWorkWaitingRequest(ctx, db.AddWorkWaitingRequestParams{
				OrganizationID: s.org.ID, ConversationID: conv.ID, ProjectID: project.ID, Reason: waiting[0],
			}); err != nil {
				return err
			}
			waiting = waiting[1:]
		}
	}
	// New mail to the support address becomes a request of the project (TMS-48).
	return s.q.SetWorkMailbox(ctx, db.SetWorkMailboxParams{OrganizationID: s.org.ID, ChannelInstanceID: s.channels["email"].ID, ProjectID: i8(project.ID)})
}
