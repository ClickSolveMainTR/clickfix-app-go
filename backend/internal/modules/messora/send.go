package messora

import (
	"context"
	"errors"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	mc "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/messora"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var _ mc.Lookup = (*Events)(nil)

// SendContext implements mc.Lookup. ClickFix refuses an automatic reply
// itself when Messora would (owner, paused, opted out: contract v1 §6), so
// a refused one never reaches the customer twice or races a person.
func (e *Events) SendContext(ctx context.Context, inst channels.Instance, msg channels.OutboundMessage) (mc.SendContext, error) {
	conn, err := e.svc.q.GetMessoraConnectionByInstance(ctx, db.GetMessoraConnectionByInstanceParams{OrganizationID: inst.OrganizationID, ChannelInstanceID: inst.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return mc.SendContext{}, channels.Permanent("disconnected", mc.Notice(DisconnectedMessage))
	}
	if err != nil {
		return mc.SendContext{}, err
	}
	row, err := e.svc.q.MessoraSendContext(ctx, db.MessoraSendContextParams{OrganizationID: inst.OrganizationID, Uuid: msg.MessageUUID})
	if errors.Is(err, pgx.ErrNoRows) {
		return mc.SendContext{}, channels.Permanent("not_found", errors.New("message not found"))
	}
	if err != nil {
		return mc.SendContext{}, err
	}
	convID, err := uuid.Parse(row.ExternalThreadID.String)
	if err != nil {
		return mc.SendContext{}, channels.Permanent("no_conversation", mc.Notice("Bu konuşma Messora'da başlamadı; müşteri yazınca cevap verilebilir."))
	}
	mconv, err := e.svc.q.GetMessoraConversation(ctx, db.GetMessoraConversationParams{OrganizationID: inst.OrganizationID, ConnectionID: conn.ID, ConversationID: convID})
	if errors.Is(err, pgx.ErrNoRows) {
		return mc.SendContext{}, channels.Permanent("no_conversation", mc.Notice("Konuşma bu Messora bağlantısında bulunamadı."))
	}
	if err != nil {
		return mc.SendContext{}, err
	}
	num, err := e.svc.q.GetMessoraNumberForOrg(ctx, db.GetMessoraNumberForOrgParams{OrganizationID: inst.OrganizationID, ConnectionID: conn.ID, PhoneNumberID: mconv.PhoneNumberID})
	if errors.Is(err, pgx.ErrNoRows) {
		return mc.SendContext{}, channels.Permanent("number_closed", mc.Notice("Numara artık bu bağlantıya açık değil."))
	}
	if err != nil {
		return mc.SendContext{}, err
	}
	sc := mc.SendContext{
		APIBase: conn.ApiBase, ConversationID: convID.String(), PhoneNumberID: mconv.PhoneNumberID.String(),
		LastMessageID: row.LastExternalID,
	}
	if row.SenderType == convmodel.SenderAgent {
		sc.Sender = mc.Sender{Kind: mc.SenderAgent, ID: clip(row.SenderUuid, 100), Name: clip(row.SenderName, 80)}
		if sc.Sender.ID == "" {
			sc.Sender.ID = "clickfix"
		}
		if sc.Sender.Name == "" {
			sc.Sender.Name = "ClickFix"
		}
		// Contract v1 §6.3: a person writing pauses both sides' automatic
		// replies; Messora confirms with automatic_replies_changed.
		if err := e.setPaused(ctx, conn, convID.String(), mconv.PhoneNumberID.String(), true, time.Now()); err != nil {
			return mc.SendContext{}, err
		}
		return sc, nil
	}
	// Bot messages: auto-replies carry auto_reply, AI answers do not.
	kind, owner := mc.SenderAI, num.AiReplies
	if auto, _ := msg.Attributes["auto_reply"].(string); auto != "" {
		kind, owner = mc.SenderAutomation, num.Automations
	}
	sc.Sender = mc.Sender{Kind: kind, ID: "clickfix-" + kind, Name: "ClickFix"}
	if owner != mc.OwnerClickFix {
		return mc.SendContext{}, channels.Permanent(mc.CodeAutomaticRepliesNotOwned, mc.Notice("Bu numarada otomatik cevapları Messora veriyor; otomatik cevap gönderilmedi."))
	}
	if mconv.Paused {
		return mc.SendContext{}, channels.Permanent(mc.CodeAutomaticRepliesPaused, mc.Notice("Bu konuşmada otomatik cevaplar durduruldu; otomatik cevap gönderilmedi."))
	}
	if mconv.ContactID.Valid {
		out, err := e.svc.q.GetMessoraContactOptedOut(ctx, db.GetMessoraContactOptedOutParams{OrganizationID: inst.OrganizationID, ConnectionID: conn.ID, ContactID: mconv.ContactID.Bytes})
		if err != nil {
			return mc.SendContext{}, err
		}
		if out {
			return mc.SendContext{}, channels.Permanent(mc.CodeContactOptedOut, mc.Notice("Kişi mesaj almak istemiyor."))
		}
	}
	return sc, nil
}

// ConversationAPI implements mc.Lookup.
func (e *Events) ConversationAPI(ctx context.Context, inst channels.Instance, threadID string) (string, string, bool, error) {
	convID, err := uuid.Parse(threadID)
	if err != nil {
		return "", "", false, nil
	}
	conn, err := e.svc.q.GetMessoraConnectionByInstance(ctx, db.GetMessoraConnectionByInstanceParams{OrganizationID: inst.OrganizationID, ChannelInstanceID: inst.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	if _, err := e.svc.q.GetMessoraConversation(ctx, db.GetMessoraConversationParams{OrganizationID: inst.OrganizationID, ConnectionID: conn.ID, ConversationID: convID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", false, nil
		}
		return "", "", false, err
	}
	return conn.ApiBase, convID.String(), true, nil
}

// SendFailed implements mc.Lookup: a 401 disconnects the channel; a 404 or
// AUTOMATIC_REPLIES_NOT_OWNED reads the settings again (contract v1 §8).
func (e *Events) SendFailed(ctx context.Context, inst channels.Instance, err error) {
	conn, gerr := e.svc.q.GetMessoraConnectionByInstance(ctx, db.GetMessoraConnectionByInstanceParams{OrganizationID: inst.OrganizationID, ChannelInstanceID: inst.ID})
	if gerr != nil {
		return
	}
	var ae *mc.APIError
	if !errors.As(err, &ae) {
		return
	}
	if ae.Status == http.StatusUnauthorized {
		if uerr := e.svc.Unauthorized(ctx, conn); uerr != nil {
			e.log.Warn("messora_unauthorized_failed", "connection", conn.Uuid, "error", uerr)
		}
		return
	}
	if _, rerr := e.svc.Refresh(ctx, conn.OrganizationID, conn.Uuid); rerr != nil {
		e.log.Warn("messora_settings_refresh_failed", "connection", conn.Uuid, "error", rerr)
	}
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
