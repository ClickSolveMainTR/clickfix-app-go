package messora

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/model"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	mc "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/messora"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Conversations is the part of the conversations service the Messora
// events need.
type Conversations interface {
	Receive(ctx context.Context, inst channels.Instance, res channels.WebhookResult) (convusecase.ReceiveResult, error)
	RecordExternalOutbound(ctx context.Context, inst channels.Instance, in convusecase.ExternalOutbound) (bool, error)
	ArchiveInbound(ctx context.Context, inst channels.Instance, external string, files []channels.InboundAttachment) error
	Update(ctx context.Context, in convusecase.UpdateInput) (db.Conversation, error)
}

// ContactEraser erases what one inbox knows about a deleted person
// (compliance).
type ContactEraser interface {
	EraseChannelContact(ctx context.Context, org, instanceID int64, channelType, externalID string) error
}

// errNotYet answers a webhook with 500 so Messora delivers it again later:
// the message it refers to is not stored yet (statuses and media may come
// before the message, contract v1 §5).
var errNotYet = errors.New("messora: referenced message not stored yet")

// Events maps Messora's conversation events into the ClickFix inbox and
// answers what the adapter needs before a send (MCF-3).
type Events struct {
	svc    *Service
	conv   Conversations
	eraser ContactEraser
	log    *slog.Logger
}

// NewEvents builds the handler; register it with Service.WithEvents and the
// adapter's WithLookup.
func NewEvents(svc *Service, conv Conversations, eraser ContactEraser) *Events {
	return &Events{svc: svc, conv: conv, eraser: eraser, log: svc.log}
}

// WithEraser sets who erases a deleted contact (compliance).
func (e *Events) WithEraser(c ContactEraser) *Events { e.eraser = c; return e }

// HandleEvent implements EventHandler.
func (e *Events) HandleEvent(ctx context.Context, conn db.MessoraConnection, inst channels.Instance, env mc.Envelope) error {
	switch env.Type {
	case "message.received":
		var m mc.Message
		if json.Unmarshal(env.Data, &m) != nil {
			return nil
		}
		return e.received(ctx, conn, inst, m)
	case "message.sent":
		var m mc.Message
		if json.Unmarshal(env.Data, &m) != nil {
			return nil
		}
		return e.sent(ctx, conn, inst, m, env.CreatedAt)
	case "message.status":
		var st mc.Status
		if json.Unmarshal(env.Data, &st) != nil {
			return nil
		}
		return e.status(ctx, conn, inst, st)
	case "message.media_stored":
		var ms mc.MediaStored
		if json.Unmarshal(env.Data, &ms) != nil {
			return nil
		}
		return e.mediaStored(ctx, conn, inst, ms)
	case "conversation.closed", "conversation.reopened":
		var ch mc.ConversationChange
		if json.Unmarshal(env.Data, &ch) != nil {
			return nil
		}
		return e.closedOrReopened(ctx, conn, inst, ch, env.Type == "conversation.closed")
	case "conversation.automatic_replies_changed":
		var ch mc.ConversationChange
		if json.Unmarshal(env.Data, &ch) != nil || ch.Paused == nil {
			return nil
		}
		at := firstTime(ch.OccurredAt, env.CreatedAt)
		return e.setPaused(ctx, conn, ch.ConversationID, ch.PhoneNumberID, *ch.Paused, at)
	case "contact.opted_out", "contact.opted_in":
		var ch mc.ContactChange
		if json.Unmarshal(env.Data, &ch) != nil {
			return nil
		}
		id, err := uuid.Parse(ch.ID())
		if err != nil {
			return nil
		}
		return e.svc.q.SetMessoraContactOptedOut(ctx, db.SetMessoraContactOptedOutParams{
			ConnectionID: conn.ID, ContactID: id, OrganizationID: conn.OrganizationID,
			OptedOut: env.Type == "contact.opted_out", ChangedAt: eventTime(env.CreatedAt),
		})
	case "contact.deleted":
		var ch mc.ContactChange
		if json.Unmarshal(env.Data, &ch) != nil || ch.ID() == "" {
			return nil
		}
		return e.contactDeleted(ctx, conn, inst, ch.ID())
	}
	// conversation.assigned, contact.updated: nothing to keep in ClickFix yet.
	return nil
}

// number answers the number of an event if it is open to this connection;
// ok=false hides the event (a connection sees only its own numbers).
func (e *Events) number(ctx context.Context, conn db.MessoraConnection, phoneNumberID string) (db.MessoraNumber, bool, error) {
	id, err := uuid.Parse(phoneNumberID)
	if err != nil {
		return db.MessoraNumber{}, false, nil
	}
	n, err := e.svc.q.GetMessoraNumberForOrg(ctx, db.GetMessoraNumberForOrgParams{OrganizationID: conn.OrganizationID, ConnectionID: conn.ID, PhoneNumberID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.MessoraNumber{}, false, nil
	}
	return n, err == nil, err
}

func (e *Events) remember(ctx context.Context, conn db.MessoraConnection, m mc.Message) (uuid.UUID, error) {
	convID, err := uuid.Parse(m.ConversationID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("messora: conversation id: %w", err)
	}
	phone, _ := uuid.Parse(m.PhoneNumberID)
	contact := pgtype.UUID{}
	if id, err := uuid.Parse(m.Contact.ID); err == nil {
		contact = pgtype.UUID{Bytes: id, Valid: true}
	}
	return convID, e.svc.q.UpsertMessoraConversation(ctx, db.UpsertMessoraConversationParams{
		ConnectionID: conn.ID, ConversationID: convID, OrganizationID: conn.OrganizationID, PhoneNumberID: phone, ContactID: contact,
	})
}

func (e *Events) received(ctx context.Context, conn db.MessoraConnection, inst channels.Instance, m mc.Message) error {
	num, ok, err := e.number(ctx, conn, m.PhoneNumberID)
	if err != nil || !ok || m.MessageID == "" {
		return err
	}
	convID, err := e.remember(ctx, conn, m)
	if err != nil {
		return nil // unusable payload
	}
	paused, optedOut, err := e.automaticState(ctx, conn, convID, m.Contact.ID)
	if err != nil {
		return err
	}
	// A campaign message the customer answers is shown before the answer
	// (contract v1 §7); Messora sends no event of its own for it.
	if c := m.Campaign; c != nil && c.MessageID != "" {
		camp := e.inbound(conn, inst, m)
		camp.ExternalID, camp.Text, camp.Kind, camp.At = c.MessageID, c.Text, convmodel.KindText, c.SentAt
		camp.Attachments = nil
		camp.Attributes = map[string]any{"messora": map[string]any{
			"conversation_id": m.ConversationID, "phone_number_id": m.PhoneNumberID,
			"campaign": map[string]any{"id": c.ID, "name": c.Name},
		}}
		author := "Messora · Kampanya"
		if strings.TrimSpace(c.Name) != "" {
			author += ": " + strings.TrimSpace(c.Name)
		}
		if _, err := e.conv.RecordExternalOutbound(ctx, inst, convusecase.ExternalOutbound{Message: camp, Author: author, Automatic: true}); err != nil {
			return err
		}
	}
	in := e.inbound(conn, inst, m)
	in.Attributes["ai_disabled"] = num.AiReplies != mc.OwnerClickFix || paused || optedOut
	in.Attributes["automation_disabled"] = num.Automations != mc.OwnerClickFix || paused || optedOut
	if m.WindowExpiresAt != nil {
		in.Attributes["window_expires_at"] = m.WindowExpiresAt.UTC().Format(time.RFC3339)
	}
	if m.Campaign != nil {
		in.Attributes["campaign"] = map[string]any{"id": m.Campaign.ID, "name": m.Campaign.Name, "message_id": m.Campaign.MessageID}
	}
	_, err = e.conv.Receive(ctx, inst, channels.WebhookResult{Messages: []channels.InboundMessage{in}})
	return err
}

// inbound maps a Messora message to the inbox's shape. The customer is the
// Messora contact, scoped to this inbox (the same phone may be a contact in
// two workspaces); the Messora conversation is the thread.
func (e *Events) inbound(conn db.MessoraConnection, inst channels.Instance, m mc.Message) channels.InboundMessage {
	kind := convmodel.KindText
	switch m.MessageType {
	case "", "text":
	case "template":
		kind = convmodel.KindTemplate
	case "interactive", "button":
		kind = convmodel.KindInteractive
	case "image", "video", "audio", "document", "sticker":
		kind = convmodel.KindMedia
	default:
		if m.Media == nil && m.Text == "" {
			kind = convmodel.KindUnsupported
		}
	}
	in := channels.InboundMessage{
		ExternalID: m.MessageID,
		From: channels.Sender{
			ExternalID: m.Contact.ID, InstanceScoped: true, Name: m.Contact.Name, Phone: m.Contact.Phone,
			Username: m.Contact.WAUsername, Meta: map[string]any{"wa_user_id": m.Contact.WAUserID},
		},
		Kind: kind, Text: m.Text, ThreadID: m.ConversationID, At: m.OccurredAt,
		Attributes: map[string]any{"messora": map[string]any{
			"conversation_id": m.ConversationID, "phone_number_id": m.PhoneNumberID, "message_id": m.MessageID,
		}},
	}
	if m.Media != nil && m.Media.ID != "" && m.Media.Status != mc.MediaStatusFailed {
		in.Attachments = []channels.InboundAttachment{e.attachment(conn, inst, m.ConversationID, *m.Media)}
	}
	return in
}

// attachment downloads a Messora file into ClickFix storage when the inbox
// stores the message; the browser never sees a Messora address.
func (e *Events) attachment(conn db.MessoraConnection, inst channels.Instance, conversationID string, md mc.Media) channels.InboundAttachment {
	name := md.Filename
	if name == "" {
		name = "messora-" + md.ID
	}
	return channels.InboundAttachment{
		Filename: name, ContentType: md.MimeType, Size: md.SizeBytes,
		Open: func(ctx context.Context) (io.ReadCloser, error) {
			data, _, err := e.svc.client.API(conn.ApiBase, inst.Credentials[mc.FieldAPIKey]).Media(ctx, conversationID, md.ID)
			if err != nil {
				return nil, err
			}
			return io.NopCloser(bytes.NewReader(data)), nil
		},
	}
}

func (e *Events) automaticState(ctx context.Context, conn db.MessoraConnection, convID uuid.UUID, contactID string) (paused, optedOut bool, err error) {
	c, err := e.svc.q.GetMessoraConversation(ctx, db.GetMessoraConversationParams{OrganizationID: conn.OrganizationID, ConnectionID: conn.ID, ConversationID: convID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, false, err
	}
	paused = err == nil && c.Paused
	if id, perr := uuid.Parse(contactID); perr == nil {
		optedOut, err = e.svc.q.GetMessoraContactOptedOut(ctx, db.GetMessoraContactOptedOutParams{OrganizationID: conn.OrganizationID, ConnectionID: conn.ID, ContactID: id})
		if err != nil {
			return false, false, err
		}
	}
	return paused, optedOut, nil
}

// sent stores a message written in Messora's panel or on the phone. Our own
// sends (author.system clickfix) are already in ClickFix: the 202 answer
// gave them their Messora id, and only one connection sees a number.
func (e *Events) sent(ctx context.Context, conn db.MessoraConnection, inst channels.Instance, m mc.Message, at time.Time) error {
	_, ok, err := e.number(ctx, conn, m.PhoneNumberID)
	if err != nil || !ok || m.MessageID == "" {
		return err
	}
	convID, err := e.remember(ctx, conn, m)
	if err != nil {
		return nil
	}
	author := mc.Author{System: mc.SystemMessora, Kind: mc.SenderAgent}
	if m.Author != nil {
		author = *m.Author
	}
	if author.System == mc.SystemClickFix {
		return nil
	}
	human := author.Kind == mc.SenderAgent || author.Kind == ""
	if human {
		// Contract v1 §6.3: a person writing on either side pauses both
		// sides' automatic replies; Messora also sends the change.
		if err := e.setPaused(ctx, conn, m.ConversationID, m.PhoneNumberID, true, firstTime(m.OccurredAt, at)); err != nil {
			return err
		}
	}
	_ = convID
	out := e.inbound(conn, inst, m)
	_, err = e.conv.RecordExternalOutbound(ctx, inst, convusecase.ExternalOutbound{Message: out, Author: author.DisplayName(), Automatic: !human})
	return err
}

func (e *Events) status(ctx context.Context, conn db.MessoraConnection, inst channels.Instance, st mc.Status) error {
	switch st.Status {
	case channels.StatusDelivered, channels.StatusRead, channels.StatusFailed:
	default:
		return nil // sent, unknown: nothing to show
	}
	if _, ok, err := e.number(ctx, conn, st.PhoneNumberID); err != nil || !ok || st.MessageID == "" {
		return err
	}
	found, err := e.svc.q.MessoraMessageExists(ctx, db.MessoraMessageExistsParams{
		OrganizationID: conn.OrganizationID, ChannelInstanceID: pgtype.Int8{Int64: inst.ID, Valid: true},
		ExternalID: pgtype.Text{String: st.MessageID, Valid: true},
	})
	if err != nil {
		return err
	}
	if !found {
		return errNotYet
	}
	update := channels.StatusUpdate{ExternalID: st.MessageID, Status: st.Status, At: st.OccurredAt}
	if st.Error != nil {
		update.Error = strings.TrimSpace(st.Error.Code + " " + st.Error.Message)
	}
	_, err = e.conv.Receive(ctx, inst, channels.WebhookResult{Statuses: []channels.StatusUpdate{update}})
	return err
}

func (e *Events) mediaStored(ctx context.Context, conn db.MessoraConnection, inst channels.Instance, ms mc.MediaStored) error {
	if _, ok, err := e.number(ctx, conn, ms.PhoneNumberID); err != nil || !ok || ms.MessageID == "" || ms.Media.ID == "" {
		return err
	}
	if ms.Media.Status == mc.MediaStatusFailed {
		return nil // Messora could not keep the file: nothing to download
	}
	err := e.conv.ArchiveInbound(ctx, inst, ms.MessageID, []channels.InboundAttachment{e.attachment(conn, inst, ms.ConversationID, ms.Media)})
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotYet
	}
	return err
}

// closedOrReopened follows a close or reopen made in Messora. Our own
// change comes back with this connection's id and is skipped, so a close
// never loops between the two apps.
func (e *Events) closedOrReopened(ctx context.Context, conn db.MessoraConnection, inst channels.Instance, ch mc.ConversationChange, closed bool) error {
	if ch.Actor.ConnectionID != "" && ch.Actor.ConnectionID == conn.ConnectionID.String() {
		return nil
	}
	if _, ok, err := e.number(ctx, conn, ch.PhoneNumberID); err != nil || !ok {
		return err
	}
	c, err := e.svc.q.FindConversationByThread(ctx, db.FindConversationByThreadParams{
		OrganizationID: conn.OrganizationID, ChannelInstanceID: pgtype.Int8{Int64: inst.ID, Valid: true},
		ExternalThreadID: pgtype.Text{String: ch.ConversationID, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	isClosed := c.Status == convmodel.StatusResolved || c.Status == convmodel.StatusClosed
	if isClosed == closed {
		return nil
	}
	// Resolved, not closed: when the customer writes again the conversation
	// opens again, as it does in Messora (contract v1 §6.4).
	status := convmodel.StatusOpen
	if closed {
		status = convmodel.StatusResolved
	}
	_, err = e.conv.Update(ctx, convusecase.UpdateInput{
		OrganizationID: conn.OrganizationID, ConversationUUID: c.Uuid,
		Actor: convusecase.Actor{Name: "Messora"}, Status: &status,
	})
	return err
}

func (e *Events) setPaused(ctx context.Context, conn db.MessoraConnection, conversationID, phoneNumberID string, paused bool, at time.Time) error {
	convID, err := uuid.Parse(conversationID)
	if err != nil {
		return nil
	}
	phone, err := uuid.Parse(phoneNumberID)
	if err != nil {
		if c, gerr := e.svc.q.GetMessoraConversation(ctx, db.GetMessoraConversationParams{OrganizationID: conn.OrganizationID, ConnectionID: conn.ID, ConversationID: convID}); gerr == nil {
			phone = c.PhoneNumberID
		} else {
			return nil
		}
	}
	return e.svc.q.SetMessoraConversationPaused(ctx, db.SetMessoraConversationPausedParams{
		ConnectionID: conn.ID, ConversationID: convID, OrganizationID: conn.OrganizationID,
		PhoneNumberID: phone, Paused: paused, ChangedAt: eventTime(at),
	})
}

func (e *Events) contactDeleted(ctx context.Context, conn db.MessoraConnection, inst channels.Instance, contactID string) error {
	if e.eraser != nil {
		if err := e.eraser.EraseChannelContact(ctx, conn.OrganizationID, inst.ID, mc.Type, contactID); err != nil {
			return err
		}
	}
	if id, err := uuid.Parse(contactID); err == nil {
		return e.svc.q.DeleteMessoraContact(ctx, db.DeleteMessoraContactParams{OrganizationID: conn.OrganizationID, ConnectionID: conn.ID, ContactID: id})
	}
	return nil
}

func firstTime(a, b time.Time) time.Time {
	if !a.IsZero() {
		return a
	}
	if !b.IsZero() {
		return b
	}
	return time.Now()
}

func eventTime(t time.Time) pgtype.Timestamptz {
	if t.IsZero() {
		t = time.Now()
	}
	return ts(t.UTC())
}
