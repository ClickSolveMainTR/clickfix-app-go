package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// portalInboxName is the first name of the portal's inbox; it can be renamed.
const portalInboxName = "Destek portalı"

// PortalMessage is what a customer writes in the support portal (TMS-47).
type PortalMessage struct {
	OrganizationID int64
	ContactID      int64
	// ConversationID is the conversation they answer; 0 opens a new one with
	// Subject.
	ConversationID int64
	Subject        string
	Content        string
	// Key makes a repeated send of the same customer idempotent.
	Key uuid.UUID
	// Files were stored ownerless for this message.
	Files []uuid.UUID
	// Before runs in the transaction ahead of everything else, with the
	// answered conversation locked. After runs once a new message is stored.
	Before func(ctx context.Context, tx *repository.Tx) error
	After  func(ctx context.Context, tx *repository.Tx, conv db.Conversation) error
}

// PortalReceived is the outcome of ReceivePortal. A Duplicate changed nothing.
type PortalReceived struct {
	Conversation db.Conversation
	Message      db.Message
	Duplicate    bool
}

// errPortalDuplicate takes back a conversation whose first message is stored.
var errPortalDuplicate = errors.New("conversations: portal message is stored already")

// ReceivePortal stores a message of a customer. Whoever calls it checks in
// Before that the customer may write there. For the inbox it is a message like
// that of any channel; a resolved or closed conversation opens again.
func (s *Service) ReceivePortal(ctx context.Context, in PortalMessage) (PortalReceived, error) {
	in.Content = strings.TrimSpace(in.Content)
	if in.Content == "" && len(in.Files) == 0 || utf8.RuneCountInString(in.Content) > MaxMessageLength || in.Key == uuid.Nil {
		return PortalReceived{}, ErrInvalid
	}
	var contact db.Contact
	var app repository.Appended
	created := in.ConversationID == 0
	err := s.store.InTx(ctx, func(ctx context.Context, tx *repository.Tx) error {
		var err error
		if contact, err = tx.Q.GetContactByID(ctx, db.GetContactByIDParams{OrganizationID: in.OrganizationID, ID: in.ContactID}); err != nil {
			return err
		}
		nm := repository.NewMessage{
			OrganizationID: in.OrganizationID, Direction: model.DirectionIn, SenderType: model.SenderContact, SenderContactID: contact.ID,
			Kind: model.KindText, Content: in.Content, At: s.now(),
		}
		if in.Content == "" {
			nm.Kind = model.KindMedia
		}
		var conv db.Conversation
		if created {
			if in.Before != nil {
				if err := in.Before(ctx, tx); err != nil {
					return err
				}
			}
			inst, err := portalInstance(ctx, tx.Q, in.OrganizationID)
			if err != nil {
				return err
			}
			// The key counts for this customer only.
			nm.ExternalID = fmt.Sprintf("%s:%s", contact.Uuid, in.Key)
			if conv, err = tx.CreateConversation(ctx, repository.NewConversation{
				OrganizationID: in.OrganizationID, ChannelType: channels.TypePortal, InstanceID: inst.ID, ContactID: contact.ID,
				CompanyID: contact.CompanyID.Int64, Subject: in.Subject, Source: model.SourceInbound, At: nm.At,
			}); err != nil {
				return err
			}
		} else {
			if conv, err = tx.Q.LockConversation(ctx, db.LockConversationParams{OrganizationID: in.OrganizationID, ID: in.ConversationID}); err != nil {
				return err
			}
			if in.Before != nil {
				if err := in.Before(ctx, tx); err != nil {
					return err
				}
			}
			nm.ClientID = pgtype.UUID{Bytes: in.Key, Valid: true}
		}
		nm.ConversationID, nm.InstanceID = conv.ID, conv.ChannelInstanceID.Int64
		if !created {
			_, err := tx.Q.GetMessageByClientID(ctx, db.GetMessageByClientIDParams{OrganizationID: in.OrganizationID, ConversationID: conv.ID, ClientID: nm.ClientID})
			if errors.Is(err, pgx.ErrNoRows) {
				err = tx.Q.ResolveClosedConversation(ctx, db.ResolveClosedConversationParams{OrganizationID: in.OrganizationID, ID: conv.ID})
			}
			if err != nil {
				return err
			}
		}
		if app, err = tx.AppendMessage(ctx, nm); err != nil {
			return err
		}
		if app.Duplicate {
			if created {
				return errPortalDuplicate
			}
			return nil
		}
		if len(in.Files) > 0 {
			n, err := tx.Q.AttachPortalFilesToMessage(ctx, db.AttachPortalFilesToMessageParams{
				MessageUuid: pgtype.UUID{Bytes: app.Message.Uuid, Valid: true}, OrganizationID: in.OrganizationID, Uuids: in.Files,
			})
			if err != nil {
				return err
			}
			if n != int64(len(in.Files)) {
				return fmt.Errorf("%w: files", ErrInvalid)
			}
		}
		if created {
			if err := s.emit(ctx, tx, events.ConversationsCreated, in.OrganizationID, 0, app.Conversation, map[string]any{
				"channel_type": app.Conversation.ChannelType, "contact_uuid": contact.Uuid.String(),
				"number": app.Conversation.Number, "source": model.SourceInbound,
			}); err != nil {
				return err
			}
		}
		if app.Reopened {
			if err := s.emit(ctx, tx, events.ConversationsReopened, in.OrganizationID, 0, app.Conversation, map[string]any{"by": "contact"}); err != nil {
				return err
			}
		}
		if err := s.emit(ctx, tx, events.MessagesReceived, in.OrganizationID, 0, app.Conversation, map[string]any{
			"message_uuid": app.Message.Uuid.String(), "kind": nm.Kind, "channel_type": app.Conversation.ChannelType,
			"contact_uuid": contact.Uuid.String(), "attachments": len(in.Files),
		}); err != nil || in.After == nil {
			return err
		}
		return in.After(ctx, tx, app.Conversation)
	})
	if errors.Is(err, errPortalDuplicate) {
		conv, err := s.store.Q().GetConversationByID(ctx, db.GetConversationByIDParams{OrganizationID: in.OrganizationID, ID: app.Message.ConversationID})
		return PortalReceived{Conversation: conv, Message: app.Message, Duplicate: true}, err
	}
	if err != nil {
		return PortalReceived{}, notFound(err)
	}
	out := PortalReceived{Conversation: app.Conversation, Message: app.Message, Duplicate: app.Duplicate}
	if app.Duplicate {
		return out, nil
	}
	if app.Conversation.ChannelInstanceID.Valid {
		if err := s.store.Q().TouchChannelInstanceInbound(ctx, db.TouchChannelInstanceInboundParams{
			At: pgTime(s.now()), OrganizationID: in.OrganizationID, ID: app.Conversation.ChannelInstanceID.Int64,
		}); err != nil {
			s.log.Warn("channel_instance_touch_failed", "conversation", app.Conversation.Uuid, "error", err)
		}
	}
	if created {
		s.notify(ctx, in.OrganizationID, model.LiveEvent{Type: model.EventConversationCreated, ConversationUUID: app.Conversation.Uuid})
	} else if app.Reopened {
		s.notify(ctx, in.OrganizationID, model.LiveEvent{Type: model.EventConversationUpdated, ConversationUUID: app.Conversation.Uuid})
	}
	msg := toMessage(app.Message, app.Conversation.Uuid, model.Sender{Type: model.SenderContact, UUID: &contact.Uuid, Name: contact.Name})
	if len(in.Files) > 0 {
		if files, _, err := s.messageExtras(ctx, in.OrganizationID, []int64{app.Message.ID}, []uuid.UUID{app.Message.Uuid}); err == nil {
			msg.Attachments = append(msg.Attachments, files[app.Message.Uuid]...)
		}
	}
	s.notify(ctx, in.OrganizationID, model.LiveEvent{Type: model.EventMessageCreated, ConversationUUID: app.Conversation.Uuid, Message: &msg})
	s.indexed(ctx, app.Conversation.Uuid, app.Message.Uuid, uuid.Nil)
	return out, nil
}

// portalInstance returns the portal's inbox and opens it when there is none.
func portalInstance(ctx context.Context, q *db.Queries, org int64) (db.ChannelInstance, error) {
	inst, err := q.GetPortalChannelInstance(ctx, org)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := q.CreatePortalChannelInstance(ctx, db.CreatePortalChannelInstanceParams{Name: portalInboxName, OrganizationID: org}); err != nil {
			return inst, err
		}
		inst, err = q.GetPortalChannelInstance(ctx, org)
	}
	if err == nil && inst.Status == "paused" {
		err = ErrChannelClosed
	}
	return inst, err
}
