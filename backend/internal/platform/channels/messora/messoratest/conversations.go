package messoratest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/messora"
	"github.com/google/uuid"
)

// Conversation is a conversation as Messora keeps it; it is shared by every
// connection the number is open to (and by Messora's own panel).
type Conversation struct {
	ID            string
	PhoneNumberID string
	Contact       messora.Contact
	Closed        bool
	Paused        bool
	WindowOpen    bool
	LastMessageID string
	LastAuthor    messora.Author
}

// SentMessage is a send the fake accepted.
type SentMessage struct {
	ConnectionID   string
	ConversationID string
	MessageID      string
	Request        messora.SendRequest
	IdempotencyKey string
}

type convState struct {
	convs map[string]*Conversation
	media map[string]storedMedia
	idem  map[string]string
	sent  []SentMessage
}

type storedMedia struct {
	data     []byte
	mimeType string
	stored   bool
}

func (f *Fake) state() *convState {
	if f.cs == nil {
		f.cs = &convState{convs: map[string]*Conversation{}, media: map[string]storedMedia{}, idem: map[string]string{}}
	}
	return f.cs
}

// NewConversation starts a conversation on a number with a customer; the
// service window is open.
func (f *Fake) NewConversation(phoneNumberID string, contact messora.Contact) *Conversation {
	f.mu.Lock()
	defer f.mu.Unlock()
	if contact.ID == "" {
		contact.ID = uuid.NewString()
	}
	c := &Conversation{ID: uuid.NewString(), PhoneNumberID: phoneNumberID, Contact: contact, WindowOpen: true}
	f.state().convs[c.ID] = c
	return c
}

// Conversation returns a copy of a conversation's state.
func (f *Fake) Conversation(id string) Conversation {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.state().convs[id]; c != nil {
		return *c
	}
	return Conversation{}
}

// SetConversation changes a conversation (window, opt-out) for a test.
func (f *Fake) SetConversation(id string, change func(*Conversation)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.state().convs[id]; c != nil {
		change(c)
	}
}

// Sent lists the sends the fake accepted.
func (f *Fake) Sent() []SentMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SentMessage(nil), f.state().sent...)
}

// StoreMedia keeps a file; stored=false answers MEDIA_NOT_STORED until
// MarkMediaStored.
func (f *Fake) StoreMedia(data []byte, mimeType string, stored bool) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.NewString()
	f.state().media[id] = storedMedia{data: data, mimeType: mimeType, stored: stored}
	return id
}

// MarkMediaStored finishes storing a file and queues message.media_stored.
func (f *Fake) MarkMediaStored(conversationID, messageID, mediaID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.state()
	m := st.media[mediaID]
	m.stored = true
	st.media[mediaID] = m
	conv := st.convs[conversationID]
	f.broadcast(conv.PhoneNumberID, "message.media_stored", messora.MediaStored{
		MessageID: messageID, ConversationID: conversationID, PhoneNumberID: conv.PhoneNumberID,
		Media: messora.Media{ID: mediaID, MimeType: m.mimeType, SizeBytes: int64(len(m.data)), Status: messora.MediaStatusStored},
	})
}

// CustomerWrites queues message.received to every connection the number is
// open to. A closed conversation reopens. campaign is optional.
func (f *Fake) CustomerWrites(conversationID, text string, media *messora.Media, campaign *messora.Campaign) messora.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	conv := f.state().convs[conversationID]
	if conv.Closed {
		conv.Closed = false
		f.broadcast(conv.PhoneNumberID, "conversation.reopened", f.change(conv, messora.Actor{Kind: "contact"}))
	}
	conv.WindowOpen = true
	exp := f.now().Add(24 * time.Hour).UTC()
	m := messora.Message{
		MessageID: uuid.NewString(), ConversationID: conv.ID, PhoneNumberID: conv.PhoneNumberID, Contact: conv.Contact,
		MessageType: "text", Text: text, Media: media, Wamid: "wamid." + randHex(8), Campaign: campaign,
		WindowExpiresAt: &exp, OccurredAt: f.now().UTC(),
	}
	if media != nil {
		m.MessageType = "document"
	}
	conv.LastMessageID, conv.LastAuthor = m.MessageID, messora.Author{}
	f.broadcast(conv.PhoneNumberID, "message.received", m)
	return m
}

// PanelAgentWrites is a member answering in Messora's own panel: the
// message goes out as message.sent and automatic replies pause.
func (f *Fake) PanelAgentWrites(conversationID, name, text string) messora.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	conv := f.state().convs[conversationID]
	author := messora.Author{System: messora.SystemMessora, Kind: messora.SenderAgent, ID: "member-1", Name: name}
	m := f.sentEvent(conv, uuid.NewString(), "text", text, author)
	f.pause(conv, messora.Actor{Kind: "member", ID: "member-1", Name: name})
	return m
}

// AdvanceAs records a message the test pretends came in between (by a
// panel member), without queuing events.
func (f *Fake) AdvanceAs(conversationID, name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	conv := f.state().convs[conversationID]
	conv.LastMessageID = uuid.NewString()
	conv.LastAuthor = messora.Author{System: messora.SystemMessora, Kind: messora.SenderAgent, ID: "member-1", Name: name}
	return conv.LastMessageID
}

func (f *Fake) sentEvent(conv *Conversation, id, typ, text string, author messora.Author) messora.Message {
	m := messora.Message{
		MessageID: id, ConversationID: conv.ID, PhoneNumberID: conv.PhoneNumberID, Contact: conv.Contact,
		MessageType: typ, Text: text, Wamid: "wamid." + randHex(8), Author: &author, OccurredAt: f.now().UTC(),
	}
	conv.LastMessageID, conv.LastAuthor = id, author
	f.broadcast(conv.PhoneNumberID, "message.sent", m)
	return m
}

func (f *Fake) pause(conv *Conversation, actor messora.Actor) {
	if conv.Paused {
		return
	}
	conv.Paused = true
	f.broadcast(conv.PhoneNumberID, "conversation.automatic_replies_changed", f.change(conv, actor))
}

func (f *Fake) change(conv *Conversation, actor messora.Actor) messora.ConversationChange {
	p := conv.Paused
	return messora.ConversationChange{
		ConversationID: conv.ID, PhoneNumberID: conv.PhoneNumberID, Contact: conv.Contact,
		Paused: &p, Actor: actor, OccurredAt: f.now().UTC(),
	}
}

// broadcast queues an event to every active connection the number is open
// to (a connection sees only its own numbers).
func (f *Fake) broadcast(phoneNumberID, typ string, data any) {
	for _, c := range f.conns {
		if c.Status != "active" {
			continue
		}
		for _, n := range c.Numbers {
			if n.ID == phoneNumberID {
				f.queueEvent(c, typ, data)
				break
			}
		}
	}
}

// ContactEvent queues a contact.* event to every connection of the number.
func (f *Fake) ContactEvent(conversationID, typ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	conv := f.state().convs[conversationID]
	switch typ {
	case "contact.opted_out":
		conv.Contact.OptedOut = true
	case "contact.opted_in":
		conv.Contact.OptedOut = false
	}
	f.broadcast(conv.PhoneNumberID, typ, messora.ContactChange{ContactID: conv.Contact.ID, Contact: conv.Contact})
}

// PanelCloses closes the conversation in Messora's panel.
func (f *Fake) PanelCloses(conversationID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	conv := f.state().convs[conversationID]
	conv.Closed = true
	f.broadcast(conv.PhoneNumberID, "conversation.closed", f.change(conv, messora.Actor{Kind: "member", ID: "member-1", Name: "Ayşe"}))
}

func (c *Conn) owner(phoneNumberID string) (messora.Number, bool) {
	for _, n := range c.Numbers {
		if n.ID == phoneNumberID {
			return n, true
		}
	}
	return messora.Number{}, false
}

// serveConversations answers the conversation routes; false = not one.
func (f *Fake) serveConversations(w http.ResponseWriter, r *http.Request, c *Conn, path string, raw []byte) bool {
	st := f.state()
	if r.Method == http.MethodPost && path == "/media" {
		ct := r.Header.Get("Content-Type")
		if r.URL.Query().Get("phone_number_id") == "" || ct == "" || ct == "application/octet-stream" {
			writeErr(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "phone_number_id and the file's real Content-Type are required")
			return true
		}
		if ct == "image/gif" {
			writeErr(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "unsupported media type")
			return true
		}
		id := uuid.NewString()
		st.media[id] = storedMedia{data: raw, mimeType: r.Header.Get("Content-Type"), stored: true}
		writeJSON(w, http.StatusCreated, map[string]any{"data": map[string]any{"id": id}})
		return true
	}
	if !strings.HasPrefix(path, "/conversations/") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, "/conversations/"), "/")
	conv := st.convs[parts[0]]
	if conv == nil {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return true
	}
	if _, ok := c.owner(conv.PhoneNumberID); !ok {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return true
	}
	self := messora.Actor{Kind: "connection", ConnectionID: c.ID}
	switch {
	case r.Method == http.MethodPost && len(parts) == 2 && parts[1] == "messages":
		f.send(w, r, c, conv, raw)
	case r.Method == http.MethodGet && len(parts) == 3 && parts[1] == "media":
		m, ok := st.media[parts[2]]
		switch {
		case !ok:
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "media not found")
		case !m.stored:
			writeErr(w, http.StatusConflict, messora.CodeMediaNotStored, "media not stored yet")
		default:
			w.Header().Set("Content-Type", m.mimeType)
			_, _ = w.Write(m.data)
		}
	case r.Method == http.MethodPost && len(parts) == 2 && parts[1] == "close":
		if !conv.Closed {
			conv.Closed = true
			f.broadcast(conv.PhoneNumberID, "conversation.closed", f.change(conv, self))
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"closed": true}})
	case r.Method == http.MethodPost && len(parts) == 2 && parts[1] == "reopen":
		if conv.Closed {
			conv.Closed = false
			f.broadcast(conv.PhoneNumberID, "conversation.reopened", f.change(conv, self))
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"closed": false}})
	case r.Method == http.MethodPut && len(parts) == 2 && parts[1] == "automatic-replies":
		var body struct {
			Paused bool `json:"paused"`
		}
		_ = json.Unmarshal(raw, &body)
		if conv.Paused != body.Paused {
			conv.Paused = body.Paused
			f.broadcast(conv.PhoneNumberID, "conversation.automatic_replies_changed", f.change(conv, self))
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"paused": conv.Paused}})
	default:
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "unknown fake route "+r.Method+" "+path)
	}
	return true
}

func (f *Fake) send(w http.ResponseWriter, r *http.Request, c *Conn, conv *Conversation, raw []byte) {
	st := f.state()
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 200 {
		writeErr(w, http.StatusUnprocessableEntity, "IDEMPOTENCY_KEY_REQUIRED", "Idempotency-Key is required")
		return
	}
	if id, ok := st.idem[c.ID+"|"+key]; ok {
		writeJSON(w, http.StatusAccepted, map[string]any{"data": map[string]any{"id": id, "status": "queued"}})
		return
	}
	// Messora answers 422 to a field it does not know.
	var req messora.SendRequest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "invalid body: "+err.Error())
		return
	}
	switch req.Type {
	case "text", "template", "image", "video", "audio", "document", "reaction":
	default:
		writeErr(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "unsupported type")
		return
	}
	if req.Media != nil && req.Media.Filename != "" && req.Type != "document" {
		writeErr(w, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "filename is only for documents")
		return
	}
	if req.Sender.Kind == "" || req.Sender.ID == "" || len(req.Sender.ID) > 100 || len(req.Sender.Name) > 80 {
		writeErr(w, http.StatusUnprocessableEntity, messora.CodeSenderRequired, "sender is required")
		return
	}
	num, _ := c.owner(conv.PhoneNumberID)
	automatic := req.Sender.Kind == messora.SenderAI || req.Sender.Kind == messora.SenderAutomation
	switch {
	case req.Sender.Kind == messora.SenderAI && num.AIReplies != messora.OwnerClickFix,
		req.Sender.Kind == messora.SenderAutomation && num.Automations != messora.OwnerClickFix:
		writeErr(w, http.StatusConflict, messora.CodeAutomaticRepliesNotOwned, "automatic replies are not owned by this connection")
		return
	case automatic && conv.Paused:
		writeErr(w, http.StatusConflict, messora.CodeAutomaticRepliesPaused, "automatic replies are paused")
		return
	case req.IfLastMessageID != "" && req.IfLastMessageID != conv.LastMessageID:
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]any{
			"code": messora.CodeConversationAdvanced, "message": "conversation advanced",
			"advanced": map[string]any{"message_id": conv.LastMessageID, "author": conv.LastAuthor, "occurred_at": f.now().UTC()},
		}})
		return
	case conv.Contact.OptedOut && automatic:
		writeErr(w, http.StatusUnprocessableEntity, messora.CodeContactOptedOut, "contact opted out")
		return
	case !conv.WindowOpen && req.Type != "template":
		writeErr(w, http.StatusUnprocessableEntity, messora.CodeOutsideServiceWindow, "outside the service window")
		return
	}
	id := uuid.NewString()
	st.idem[c.ID+"|"+key] = id
	st.sent = append(st.sent, SentMessage{ConnectionID: c.ID, ConversationID: conv.ID, MessageID: id, Request: req, IdempotencyKey: key})
	writeJSON(w, http.StatusAccepted, map[string]any{"data": map[string]any{"id": id, "status": "queued"}})
	if req.Sender.Kind == messora.SenderAgent {
		f.pause(conv, messora.Actor{Kind: "connection", ConnectionID: c.ID, Name: req.Sender.Name})
	}
	text := ""
	if req.Text != nil {
		text = req.Text.Body
	}
	f.sentEvent(conv, id, req.Type, text, messora.Author{System: messora.SystemClickFix, Kind: req.Sender.Kind, ID: req.Sender.ID, Name: req.Sender.Name})
}
