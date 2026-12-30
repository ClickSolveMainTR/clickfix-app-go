package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// EraseChannelContact erases what one inbox knows about a person whose
// provider deleted them (MCF-3: Messora contact.deleted). The conversations
// of that inbox lose their texts and files and stay as anonymous records;
// the channel identity goes. When the contact has nothing left elsewhere
// (no other identity or conversation), the contact itself is erased too.
// An unknown identity is not an error.
func (s *Service) EraseChannelContact(ctx context.Context, org, instanceID int64, channelType, externalID string) error {
	ctx = orgctx.WithOrganizationID(ctx, org)
	return s.Repo.Transaction(ctx, func(q *db.Queries) error {
		ident, err := q.FindContactIdentity(ctx, db.FindContactIdentityParams{
			OrganizationID: org, ChannelType: channelType,
			ChannelInstanceID: pgtype.Int8{Int64: instanceID, Valid: true}, ExternalID: externalID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		c, err := q.ComplianceSubjectByID(ctx, db.ComplianceSubjectByIDParams{OrganizationID: org, ID: ident.ContactID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		convs, err := q.ComplianceInstanceConversations(ctx, db.ComplianceInstanceConversationsParams{
			OrganizationID: org, ContactID: c.ID, ChannelInstanceID: pgtype.Int8{Int64: instanceID, Valid: true},
		})
		if err != nil {
			return err
		}
		for _, v := range convs {
			files, err := q.ComplianceConversationAttachments(ctx, db.ComplianceConversationAttachmentsParams{OrganizationID: org, ID: v.ID})
			if err != nil {
				return err
			}
			for _, a := range files {
				if err := s.purgeAttachment(ctx, q, a); err != nil {
					return err
				}
			}
			if err := s.scrubConversation(ctx, q, org, v.ID, false); err != nil {
				return err
			}
		}
		if _, err := q.DeleteContactIdentity(ctx, db.DeleteContactIdentityParams{OrganizationID: org, ContactID: c.ID, ID: ident.ID}); err != nil {
			return err
		}
		left, err := q.ComplianceContactLeftovers(ctx, db.ComplianceContactLeftoversParams{OrganizationID: org, ContactID: c.ID})
		if err != nil || left > 0 {
			return err
		}
		return s.erase(ctx, q, org, c)
	})
}
