package messora

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
)

// SendContext is what ClickFix knows about a send before it calls Messora.
type SendContext struct {
	APIBase        string
	ConversationID string
	PhoneNumberID  string
	// LastMessageID is the newest Messora message id ClickFix has stored in
	// the conversation (if_last_message_id); empty sends without the check.
	LastMessageID string
	Sender        Sender
}

// Lookup is implemented by the messora module. SendContext answers a
// channels.Permanent error when ClickFix itself must not send (automatic
// replies not owned or paused, contact opted out, connection gone).
type Lookup interface {
	SendContext(ctx context.Context, inst channels.Instance, msg channels.OutboundMessage) (SendContext, error)
	// ConversationAPI names the Messora conversation of a ClickFix thread
	// id; ok=false when the conversation is not Messora's.
	ConversationAPI(ctx context.Context, inst channels.Instance, threadID string) (apiBase, conversationID string, ok bool, err error)
	// SendFailed reports a Messora answer the connection state depends on
	// (401: disconnected; AUTOMATIC_REPLIES_NOT_OWNED: read the settings).
	SendFailed(ctx context.Context, inst channels.Instance, err error)
}

// Notice is a failed send's message as the inbox shows it to the member
// (Turkish, a full sentence).
type Notice string

func (n Notice) Error() string { return string(n) }

// Messages shown with a failed send (contract v1 §8).
var sendErrorText = map[string]string{
	CodeFeatureNotInPlan:         "Messora paketiniz API'yi içermiyor.",
	CodeAutomaticRepliesNotOwned: "Bu numarada otomatik cevapları Messora veriyor; otomatik cevap gönderilmedi.",
	CodeAutomaticRepliesPaused:   "Bu konuşmada otomatik cevaplar durduruldu; otomatik cevap gönderilmedi.",
	CodeChannelDisconnected:      "WhatsApp hesabı Messora'da bağlı değil.",
	CodeOutsideServiceWindow:     "24 saatlik pencere kapandı; onaylı bir şablon gönderin.",
	CodeContactOptedOut:          "Kişi mesaj almak istemiyor.",
	CodeSenderRequired:           "Gönderen bilgisi eksik (ClickFix hatası).",
	CodeMediaNotStored:           "Dosya henüz Messora'da hazır değil.",
}

// Send implements channels.Adapter: a reply into the Messora conversation
// the ClickFix conversation is threaded to. The Idempotency-Key is derived
// from the ClickFix message, so a retry never sends twice.
func (a *Adapter) Send(ctx context.Context, inst channels.Instance, msg channels.OutboundMessage) (channels.SendResult, error) {
	if a.Lookup == nil {
		return channels.SendResult{}, channels.Permanent("not_configured", errors.New("messora: channel is not wired"))
	}
	sc, err := a.Lookup.SendContext(ctx, inst, msg)
	if err != nil {
		return channels.SendResult{}, err
	}
	api := a.Client.API(sc.APIBase, inst.Credentials[FieldAPIKey])
	key := "clickfix-" + msg.MessageUUID.String()
	reqs, err := a.requests(ctx, api, sc, msg)
	if err != nil {
		return channels.SendResult{}, a.sendError(ctx, inst, err)
	}
	var first string
	for i, req := range reqs {
		k := key
		if i > 0 {
			k = fmt.Sprintf("%s-%d", key, i)
			req.IfLastMessageID = ""
		}
		sent, err := api.SendMessage(ctx, sc.ConversationID, req, k)
		if err != nil {
			return channels.SendResult{}, a.sendError(ctx, inst, err)
		}
		if first == "" {
			first = sent.MessoraID()
		}
	}
	return channels.SendResult{ExternalID: first}, nil
}

// requests builds the sends of one message: the text (or template), or each
// file with the text as the first file's caption.
func (a *Adapter) requests(ctx context.Context, api *API, sc SendContext, msg channels.OutboundMessage) ([]SendRequest, error) {
	base := SendRequest{Sender: sc.Sender, IfLastMessageID: sc.LastMessageID}
	if msg.Template != nil {
		r := base
		r.Type = "template"
		r.Template = &TemplateBody{Name: msg.Template.Name, Language: msg.Template.Language}
		if len(msg.Template.Parameters) > 0 {
			params := make([]map[string]any, 0, len(msg.Template.Parameters))
			for _, p := range msg.Template.Parameters {
				params = append(params, map[string]any{"type": "text", "text": p})
			}
			r.Template.Components = []map[string]any{{"type": "body", "parameters": params}}
		}
		return []SendRequest{r}, nil
	}
	if len(msg.Attachments) == 0 {
		r := base
		r.Type = "text"
		r.Text = &TextBody{Body: msg.Text}
		return []SendRequest{r}, nil
	}
	out := make([]SendRequest, 0, len(msg.Attachments))
	for i, f := range msg.Attachments {
		if f.Open == nil {
			return nil, channels.Permanent("attachment_unavailable", errors.New("messora: attachment has no content"))
		}
		body, err := f.Open(ctx)
		if err != nil {
			return nil, err
		}
		contentType := fileType(f.ContentType, f.Filename)
		if strings.HasPrefix(contentType, "image/") && contentType != "image/jpeg" && contentType != "image/png" {
			// WhatsApp takes only JPEG and PNG images; WebP is for stickers
			// and GIF is refused at upload.
			_ = body.Close()
			return nil, channels.Permanent("unsupported_file", Notice("Bu dosya türü WhatsApp'ta gönderilemiyor ("+f.Filename+"). Görselleri JPEG ya da PNG olarak gönderin."))
		}
		id, err := api.UploadMedia(ctx, sc.PhoneNumberID, f.Filename, contentType, body)
		_ = body.Close()
		if err != nil {
			return nil, err
		}
		r := base
		r.Type = mediaType(contentType)
		r.Media = &MediaRef{ID: id}
		// Messora takes a file name only on documents, and no caption on
		// audio.
		if r.Type == "document" {
			r.Media.Filename = f.Filename
		}
		if i == 0 && r.Type != "audio" {
			r.Media.Caption = msg.Text
		}
		out = append(out, r)
	}
	return out, nil
}

// mediaType is the Messora message type of a file (images are JPEG or PNG
// by then).
func mediaType(contentType string) string {
	switch ct := strings.ToLower(contentType); {
	case strings.HasPrefix(ct, "image/"):
		return "image"
	case strings.HasPrefix(ct, "video/"):
		return "video"
	case strings.HasPrefix(ct, "audio/"):
		return "audio"
	}
	return "document"
}

// fileType is the file's real type for the upload's Content-Type: Messora
// refuses application/octet-stream when the type is knowable.
func fileType(contentType, filename string) string {
	ct := strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0])
	if ct != "" && ct != "application/octet-stream" {
		return ct
	}
	if byExt := mime.TypeByExtension(strings.ToLower(filepath.Ext(filename))); byExt != "" {
		return strings.SplitN(byExt, ";", 2)[0]
	}
	return "application/octet-stream"
}

// sendError maps a Messora answer to a retryable or permanent send error.
func (a *Adapter) sendError(ctx context.Context, inst channels.Instance, err error) error {
	var ae *APIError
	if !errors.As(err, &ae) {
		return err // network: retried with the same Idempotency-Key
	}
	switch {
	case ae.Status == http.StatusUnauthorized:
		a.Lookup.SendFailed(ctx, inst, err)
		return channels.Permanent("disconnected", Notice("Bağlantı koptu, yeniden bağlayın."))
	case ae.Status == http.StatusTooManyRequests || ae.Status >= 500:
		return err
	case ae.Code == CodeConversationAdvanced:
		who := "Biri"
		if adv, ok := AdvancedBy(err); ok && strings.TrimSpace(adv.Author.Name) != "" {
			who = strings.TrimSpace(adv.Author.Name)
		}
		return channels.Permanent("conversation_advanced", Notice(who+" az önce yanıtladı. Yine de gönderilsin mi? Göndermek için yeniden deneyin."))
	case ae.Code == CodeAutomaticRepliesNotOwned:
		a.Lookup.SendFailed(ctx, inst, err)
	case ae.Status == http.StatusNotFound:
		a.Lookup.SendFailed(ctx, inst, err)
		return channels.Permanent("not_found", Notice("Konuşma Messora'da bulunamadı veya numara artık bu bağlantıya açık değil."))
	}
	code := ae.Code
	if code == "" {
		code = fmt.Sprintf("http_%d", ae.Status)
	}
	if text, ok := sendErrorText[code]; ok {
		return channels.Permanent(code, Notice(text))
	}
	return channels.Permanent(code, Notice("Messora gönderimi reddetti ("+code+")."))
}

// NotifyStatus implements channels.StatusNotifier: closing and reopening in
// ClickFix closes and reopens the Messora conversation. Messora answers with
// conversation.closed/reopened carrying this connection's id, which the
// messora module skips, so the change never loops back.
func (a *Adapter) NotifyStatus(ctx context.Context, inst channels.Instance, change channels.StatusChange) error {
	if a.Lookup == nil || change.ThreadID == "" {
		return nil
	}
	closedBefore, closedAfter := isClosed(change.From), isClosed(change.To)
	if closedBefore == closedAfter {
		return nil
	}
	base, convID, ok, err := a.Lookup.ConversationAPI(ctx, inst, change.ThreadID)
	if err != nil || !ok {
		return err
	}
	api := a.Client.API(base, inst.Credentials[FieldAPIKey])
	key := "clickfix-status-" + change.EventID.String()
	if closedAfter {
		err = api.CloseConversation(ctx, convID, key)
	} else {
		err = api.ReopenConversation(ctx, convID, key)
	}
	if err == nil {
		return nil
	}
	var ae *APIError
	if errors.As(err, &ae) && ae.Status < 500 && ae.Status != http.StatusTooManyRequests {
		if ae.Status == http.StatusUnauthorized || ae.Status == http.StatusNotFound {
			a.Lookup.SendFailed(ctx, inst, err)
		}
		return channels.Permanent("messora_"+strings.ToLower(firstNonEmpty(ae.Code, http.StatusText(ae.Status))), err)
	}
	return err
}

func isClosed(status string) bool { return status == "closed" || status == "resolved" }
