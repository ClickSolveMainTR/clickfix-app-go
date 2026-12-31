package usecase

import (
	"context"
	"fmt"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
)

// ExternalOutbound is a message a person or a bot sent to the customer
// outside ClickFix, on a channel whose inbox is shared with another app
// (MCF-3: Messora's panel, the WhatsApp Business app). Message.From is the
// customer the message went to; Author is shown as the writer
// ("Messora · Ayşe").
type ExternalOutbound struct {
	Message channels.InboundMessage
	Author  string
	// Automatic: an AI or automation of the other app wrote it.
	Automatic bool
}

// RecordExternalOutbound stores an outbound message that was already sent
// by another app. It joins the conversation the customer's messages join
// and is stored once by its external id. A person's message counts as an
// agent reply, so ClickFix's AI and auto-replies stay out of that
// conversation afterwards, as when an agent writes in ClickFix.
func (s *Service) RecordExternalOutbound(ctx context.Context, inst channels.Instance, in ExternalOutbound) (bool, error) {
	m := in.Message
	if strings.TrimSpace(m.ExternalID) == "" || strings.TrimSpace(m.From.ExternalID) == "" {
		return false, fmt.Errorf("%w: external message needs an id and a recipient", ErrInvalid)
	}
	if len(m.ExternalID) > maxExternalID {
		m.ExternalID = m.ExternalID[:maxExternalID]
	}
	at := m.At
	if at.IsZero() || at.After(s.now()) {
		at = s.now()
	}
	kind := m.Kind
	if !model.Valid(kind, []string{model.KindText, model.KindMedia, model.KindInteractive, model.KindTemplate, model.KindUnsupported}) {
		kind = model.KindText
	}
	attrs, err := jsonObject(m.Attributes, map[string]any{
		"thread_id": m.ThreadID, "author_name": in.Author, "external_author": true,
	})
	if err != nil {
		return false, err
	}
	identityMeta, err := jsonObject(m.From.Meta, nil)
	if err != nil {
		return false, err
	}
	sender := model.SenderAgent
	if in.Automatic {
		sender = model.SenderBot
	}
	var (
		app     repository.Appended
		created bool
		contact db.Contact
	)
	err = s.store.InTx(ctx, func(ctx context.Context, tx *repository.Tx) error {
		scoped := int64(0)
		if m.From.InstanceScoped {
			scoped = inst.ID
		}
		rc, err := tx.ResolveContact(ctx, repository.IdentityInput{
			OrganizationID: inst.OrganizationID, ChannelType: inst.Type, InstanceID: scoped,
			ExternalID: m.From.ExternalID, DisplayName: m.From.Name, Username: m.From.Username,
			Email: m.From.Email, Phone: m.From.Phone, Meta: identityMeta,
		})
		if err != nil {
			return err
		}
		contact = rc.Contact
		conv, isNew, err := s.conversationFor(ctx, tx, inst, rc.Contact, m, at)
		if err != nil {
			return err
		}
		created = isNew
		app, err = tx.AppendMessage(ctx, repository.NewMessage{
			OrganizationID: inst.OrganizationID, ConversationID: conv.ID, InstanceID: inst.ID,
			Direction: model.DirectionOut, SenderType: sender, Kind: kind, Content: m.Text,
			Attributes: attrs, Status: model.MessageSent, ExternalID: m.ExternalID, At: at,
		})
		return err
	})
	if err != nil || app.Duplicate {
		return false, err
	}
	s.storeAttachments(ctx, inst, app.Message, m.Attachments)
	if created {
		s.notify(ctx, inst.OrganizationID, model.LiveEvent{Type: model.EventConversationCreated, ConversationUUID: app.Conversation.Uuid})
	}
	msg := toMessage(app.Message, app.Conversation.Uuid, model.Sender{Type: sender, Name: in.Author})
	s.notify(ctx, inst.OrganizationID, model.LiveEvent{Type: model.EventMessageCreated, ConversationUUID: app.Conversation.Uuid, Message: &msg})
	if len(app.Timeline) > 0 {
		s.publishTimeline(ctx, inst.OrganizationID, app.Conversation, app.Timeline)
	}
	s.indexed(ctx, app.Conversation.Uuid, app.Message.Uuid, contact.Uuid)
	return true, nil
}
