package messora

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Sender kinds of a send (contract §4) and of a message.sent author.
const (
	SenderAgent      = "agent"
	SenderAI         = "ai"
	SenderAutomation = "automation"
)

// Author systems of message.sent (contract §5).
const (
	SystemMessora  = "messora"
	SystemClickFix = "clickfix"
	SystemPhone    = "phone"
)

// Media storage states (contract §5).
const (
	MediaStatusPending = "pending"
	MediaStatusStored  = "stored"
	MediaStatusFailed  = "failed"
)

// Sender names who wrote a message sent through the API. ID is at most 100
// and Name at most 80 characters (the API refuses longer ones).
type Sender struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SendRequest is POST /conversations/{id}/messages: Messora's send body
// plus sender and if_last_message_id (contract v1 §4).
type SendRequest struct {
	Type            string        `json:"type"`
	Text            *TextBody     `json:"text,omitempty"`
	Media           *MediaRef     `json:"media,omitempty"`
	Template        *TemplateBody `json:"template,omitempty"`
	ReplyTo         string        `json:"reply_to,omitempty"`
	Reaction        *Reaction     `json:"reaction,omitempty"`
	Sender          Sender        `json:"sender"`
	IfLastMessageID string        `json:"if_last_message_id,omitempty"`
}

// TextBody is a text message.
type TextBody struct {
	Body string `json:"body"`
}

// MediaRef names an uploaded file (POST /media id).
type MediaRef struct {
	ID       string `json:"id"`
	Caption  string `json:"caption,omitempty"`
	Filename string `json:"filename,omitempty"`
}

// TemplateBody is an approved template.
type TemplateBody struct {
	Name       string           `json:"name"`
	Language   string           `json:"language"`
	Components []map[string]any `json:"components,omitempty"`
}

// Reaction is an emoji on a Messora message.
type Reaction struct {
	MessageID string `json:"message_id"`
	Emoji     string `json:"emoji"`
}

// Sent is the 202 answer of a send.
type Sent struct {
	MessageID string `json:"message_id"`
	ID        string `json:"id"`
}

// ID returns the Messora message id of the answer.
func (s Sent) MessoraID() string { return firstNonEmpty(s.MessageID, s.ID) }

// SendMessage sends into a conversation. idempotencyKey (8–200 characters)
// makes a retry safe for 24 hours.
func (a *API) SendMessage(ctx context.Context, conversationID string, req SendRequest, idempotencyKey string) (Sent, error) {
	var out Sent
	err := a.c.do(ctx, http.MethodPost, a.base+"/conversations/"+url.PathEscape(conversationID)+"/messages", a.key, idempotencyKey, req, &out)
	return out, err
}

// UploadMedia stores a file at Messora for a later send.
func (a *API) UploadMedia(ctx context.Context, phoneNumberID, filename, mimeType string, body io.Reader) (string, error) {
	u := a.base + "/media?" + url.Values{"phone_number_id": {phoneNumberID}, "filename": {filename}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", mimeType)
	req.Header.Set("Authorization", "Bearer "+a.key)
	resp, err := a.c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 300 {
		return "", parseError(resp, raw)
	}
	var out struct {
		ID   string `json:"id"`
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if id := firstNonEmpty(out.Data.ID, out.ID); id != "" {
		return id, nil
	}
	return "", errors.New("messora: media answer has no id")
}

// MaxMediaBytes caps a downloaded file (WhatsApp's own document limit).
const MaxMediaBytes = 100 << 20

// Media downloads a stored file of a conversation. A file Messora has not
// stored yet answers 409 MEDIA_NOT_STORED: wait for message.media_stored.
func (a *API) Media(ctx context.Context, conversationID, mediaID string) (data []byte, contentType string, err error) {
	u := a.base + "/conversations/" + url.PathEscape(conversationID) + "/media/" + url.PathEscape(mediaID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+a.key)
	resp, err := a.c.http.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, "", parseError(resp, raw)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, MaxMediaBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > MaxMediaBytes {
		return nil, "", fmt.Errorf("messora: media is larger than %d bytes", MaxMediaBytes)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// CloseConversation closes a conversation at Messora.
func (a *API) CloseConversation(ctx context.Context, conversationID, idempotencyKey string) error {
	return a.c.do(ctx, http.MethodPost, a.base+"/conversations/"+url.PathEscape(conversationID)+"/close", a.key, idempotencyKey, map[string]any{}, nil)
}

// ReopenConversation reopens a conversation at Messora.
func (a *API) ReopenConversation(ctx context.Context, conversationID, idempotencyKey string) error {
	return a.c.do(ctx, http.MethodPost, a.base+"/conversations/"+url.PathEscape(conversationID)+"/reopen", a.key, idempotencyKey, map[string]any{}, nil)
}

// SetAutomaticReplies pauses or resumes AI and automations in one
// conversation, on both sides (contract §6).
func (a *API) SetAutomaticReplies(ctx context.Context, conversationID string, paused bool) error {
	return a.c.do(ctx, http.MethodPut, a.base+"/conversations/"+url.PathEscape(conversationID)+"/automatic-replies", a.key, "", map[string]any{"paused": paused}, nil)
}

// ---------------------------------------------------------------------------
// Webhook payloads (contract §5, §7).

// Contact is the customer of a conversation.
type Contact struct {
	ID         string `json:"id"`
	Phone      string `json:"phone"`
	WAUserID   string `json:"wa_user_id"`
	WAUsername string `json:"wa_username"`
	Name       string `json:"name"`
	OptedOut   bool   `json:"opted_out"`
}

// Media describes a file; it never carries the file or its address.
type Media struct {
	ID        string `json:"id"`
	MimeType  string `json:"mime_type"`
	Filename  string `json:"filename"`
	SizeBytes int64  `json:"size_bytes"`
	Status    string `json:"status"`
}

// Author is who wrote a message.sent.
type Author struct {
	System string `json:"system"`
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Name   string `json:"name"`
}

// Campaign is the campaign message a customer answered (contract §7).
type Campaign struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	MessageID string    `json:"message_id"`
	SentAt    time.Time `json:"sent_at"`
	Text      string    `json:"text"`
}

// Message is the message.received and message.sent payload.
type Message struct {
	MessageID       string          `json:"message_id"`
	ConversationID  string          `json:"conversation_id"`
	PhoneNumberID   string          `json:"phone_number_id"`
	Contact         Contact         `json:"contact"`
	MessageType     string          `json:"message_type"`
	Text            string          `json:"text"`
	Media           *Media          `json:"media"`
	Template        json.RawMessage `json:"template"`
	ReplyToWamid    string          `json:"reply_to_wamid"`
	Wamid           string          `json:"wamid"`
	Author          *Author         `json:"author"`
	Campaign        *Campaign       `json:"campaign"`
	WindowExpiresAt *time.Time      `json:"window_expires_at"`
	OccurredAt      time.Time       `json:"occurred_at"`
}

// Status is the message.status payload. Statuses never go back.
type Status struct {
	MessageID      string    `json:"message_id"`
	ConversationID string    `json:"conversation_id"`
	PhoneNumberID  string    `json:"phone_number_id"`
	Wamid          string    `json:"wamid"`
	Status         string    `json:"status"`
	Error          *ErrBody  `json:"error"`
	OccurredAt     time.Time `json:"occurred_at"`
}

// ErrBody is an error object inside a payload.
type ErrBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// MediaStored is the message.media_stored payload.
type MediaStored struct {
	MessageID      string `json:"message_id"`
	ConversationID string `json:"conversation_id"`
	PhoneNumberID  string `json:"phone_number_id"`
	Media          Media  `json:"media"`
}

// Actor did a conversation change; ConnectionID is set when it was this
// (or another) API connection.
type Actor struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	ConnectionID string `json:"connection_id"`
}

// ConversationChange is the conversation.* payload.
type ConversationChange struct {
	ConversationID string    `json:"conversation_id"`
	PhoneNumberID  string    `json:"phone_number_id"`
	Contact        Contact   `json:"contact"`
	Paused         *bool     `json:"paused"`
	Actor          Actor     `json:"actor"`
	OccurredAt     time.Time `json:"occurred_at"`
}

// ContactChange is the contact.* payload.
type ContactChange struct {
	ContactID string  `json:"contact_id"`
	Contact   Contact `json:"contact"`
}

// ID returns the contact id of the change.
func (c ContactChange) ID() string { return firstNonEmpty(c.ContactID, c.Contact.ID) }

// Advanced is the message CONVERSATION_ADVANCED reports.
type Advanced struct {
	MessageID string    `json:"message_id"`
	Author    Author    `json:"author"`
	At        time.Time `json:"at"`
}

// AdvancedBy reads the message that came in between from a 409
// CONVERSATION_ADVANCED answer.
func AdvancedBy(err error) (Advanced, bool) {
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != CodeConversationAdvanced {
		return Advanced{}, false
	}
	var d struct {
		Advanced
		LastMessage *Advanced `json:"last_message"`
		Details     *Advanced `json:"details"`
	}
	_ = json.Unmarshal(ae.Details, &d)
	switch {
	case d.LastMessage != nil:
		return *d.LastMessage, true
	case d.Details != nil:
		return *d.Details, true
	}
	return d.Advanced, true
}

// DisplayName is how a message.sent author is shown: "Messora · Ayşe".
func (a Author) DisplayName() string {
	sys := map[string]string{SystemMessora: "Messora", SystemClickFix: "ClickFix", SystemPhone: "WhatsApp"}[a.System]
	if sys == "" {
		sys = "Messora"
	}
	if n := strings.TrimSpace(a.Name); n != "" {
		return sys + " · " + n
	}
	return sys
}
