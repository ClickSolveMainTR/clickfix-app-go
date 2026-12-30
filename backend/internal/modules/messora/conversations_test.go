package messora_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/messora"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	mc "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/messora"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// active connects an organization and activates the connection.
func (e *env) active(as string, ws mc.Workspace, numbers ...mc.Number) db.MessoraConnection {
	e.t.Helper()
	back := e.connect(as, ws, numbers...)
	if codes := e.deliver(); len(codes) == 0 || codes[0] != http.StatusOK {
		e.t.Fatalf("activation delivery = %v", codes)
	}
	c := e.connection(back.Get("connection"))
	if c.Status != messora.StatusActive {
		e.t.Fatalf("status = %s", c.Status)
	}
	return c
}

func (e *env) inst(c db.MessoraConnection) channels.Instance {
	e.t.Helper()
	inst, _, err := e.instances.Instance(e.ctx, c.OrganizationID, c.ChannelInstanceID)
	if err != nil {
		e.t.Fatal(err)
	}
	return inst
}

func (e *env) deliverOK() {
	e.t.Helper()
	for _, code := range e.deliver() {
		if code != http.StatusOK {
			e.t.Fatalf("delivery answered %d", code)
		}
	}
}

func (e *env) conversation(c db.MessoraConnection, messoraConv string) db.Conversation {
	e.t.Helper()
	conv, err := e.q.FindConversationByThread(e.ctx, db.FindConversationByThreadParams{
		OrganizationID: c.OrganizationID, ChannelInstanceID: pgtype.Int8{Int64: c.ChannelInstanceID, Valid: true},
		ExternalThreadID: pgtype.Text{String: messoraConv, Valid: true},
	})
	if err != nil {
		e.t.Fatalf("conversation of %s: %v", messoraConv, err)
	}
	return conv
}

type storedMsg struct {
	Direction, SenderType, Content, Status, ExternalID string
	Attrs                                              map[string]any
}

func (e *env) messages(c db.MessoraConnection) []storedMsg {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT direction, sender_type, content, status, COALESCE(external_id,''), content_attributes
		FROM messages WHERE organization_id = $1 AND channel_instance_id = $2 ORDER BY id`, c.OrganizationID, c.ChannelInstanceID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []storedMsg
	for rows.Next() {
		var m storedMsg
		var raw []byte
		if err := rows.Scan(&m.Direction, &m.SenderType, &m.Content, &m.Status, &m.ExternalID, &raw); err != nil {
			e.t.Fatal(err)
		}
		_ = json.Unmarshal(raw, &m.Attrs)
		out = append(out, m)
	}
	return out
}

// post stores a ClickFix message the way Post and PostAI do (queued) and
// sends it through the adapter, as the send worker would.
func (e *env) post(c db.MessoraConnection, messoraConv, senderType, text string, attrs map[string]any) (channels.SendResult, error) {
	e.t.Helper()
	return e.postFiles(c, messoraConv, senderType, text, attrs, nil)
}

func (e *env) postFiles(c db.MessoraConnection, messoraConv, senderType, text string, attrs map[string]any, files []channels.OutboundAttachment) (channels.SendResult, error) {
	e.t.Helper()
	conv := e.conversation(c, messoraConv)
	raw, _ := json.Marshal(attrs)
	if attrs == nil {
		raw = []byte("{}")
	}
	user := pgtype.Int8{}
	if senderType == "agent" {
		user = pgtype.Int8{Int64: e.users["ayse"].ID, Valid: true}
	}
	m, err := e.q.InsertMessage(e.ctx, db.InsertMessageParams{
		OrganizationID: c.OrganizationID, ConversationID: conv.ID, ChannelInstanceID: pgtype.Int8{Int64: c.ChannelInstanceID, Valid: true},
		Direction: "out", SenderType: senderType, SenderUserID: user, Kind: "text", Content: text,
		ContentAttributes: raw, Status: "queued", CreatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := e.adapter.Send(e.ctx, e.inst(c), channels.OutboundMessage{
		MessageUUID: m.Uuid, ConversationUUID: conv.Uuid, Kind: "text", Text: text,
		ThreadID: conv.ExternalThreadID.String, Attributes: attrs, Automatic: senderType == "bot",
		Attachments: files,
	})
	if err == nil {
		_, _ = e.pool.Exec(e.ctx, "UPDATE messages SET external_id = $1, status = 'sent' WHERE id = $2", res.ExternalID, m.ID)
	}
	return res, err
}

func sendCode(err error) string {
	var se *channels.SendError
	if !errors.As(err, &se) {
		return ""
	}
	return se.Code
}

func TestMessagesBothWaysAndPause(t *testing.T) {
	e := newEnv(t)
	n1 := number("+905321111111")
	n1.AIReplies = mc.OwnerClickFix
	n2 := number("+905322222222")
	c := e.active("ayse", workspace("Ayşe Ltd"), n1)
	conv := e.fake.NewConversation(n1.ID, mc.Contact{Name: "Zeynep", Phone: "+905551112233"})

	// The customer writes; the event comes twice and in reverse order.
	e.fake.CustomerWrites(conv.ID, "Merhaba", nil, nil)
	for _, code := range e.fake.DeliverTwice() {
		if code != http.StatusOK {
			t.Fatalf("delivery = %d", code)
		}
	}
	msgs := e.messages(c)
	if len(msgs) != 1 || msgs[0].Direction != "in" || msgs[0].Content != "Merhaba" {
		t.Fatalf("messages = %+v", msgs)
	}
	if msgs[0].Attrs["ai_disabled"] != false || msgs[0].Attrs["automation_disabled"] != true {
		t.Fatalf("owners not applied: %v", msgs[0].Attrs)
	}

	// A number not open to the connection is invisible, even if an event
	// for it arrives.
	other := e.fake.NewConversation(n2.ID, mc.Contact{Name: "Gizli"})
	e.fake.Event(c.ConnectionID.String(), "message.received", mc.Message{
		MessageID: uuid.NewString(), ConversationID: other.ID, PhoneNumberID: n2.ID, Contact: other.Contact, Text: "görünmemeli",
	})
	e.deliverOK()
	if got := len(e.messages(c)); got != 1 {
		t.Fatalf("closed number leaked: %d messages", got)
	}

	// The AI answers while ClickFix owns AI replies.
	if _, err := e.post(c, conv.ID, "bot", "Size nasıl yardımcı olabilirim?", nil); err != nil {
		t.Fatalf("ai send: %v", err)
	}
	sent := e.fake.Sent()
	if len(sent) != 1 || sent[0].Request.Sender.Kind != mc.SenderAI || sent[0].Request.Text == nil || sent[0].Request.Text.Body == "" {
		t.Fatalf("ai send = %+v", sent)
	}
	if !strings.HasPrefix(sent[0].IdempotencyKey, "clickfix-") {
		t.Fatalf("idempotency key %q", sent[0].IdempotencyKey)
	}
	// Our own message.sent comes back and is not stored twice.
	e.deliverOK()

	// A member answers in Messora's panel: shown as "Messora · Ayşe", and
	// both sides' automatic replies stop.
	e.fake.PanelAgentWrites(conv.ID, "Ayşe", "Ben bakıyorum")
	e.deliverOK()
	msgs = e.messages(c)
	if len(msgs) != 3 {
		t.Fatalf("messages = %+v", msgs)
	}
	echo := msgs[2]
	if echo.Direction != "out" || echo.SenderType != "agent" || echo.Attrs["author_name"] != "Messora · Ayşe" || echo.Status != "sent" {
		t.Fatalf("panel message = %+v", echo)
	}
	if _, err := e.post(c, conv.ID, "bot", "otomatik", nil); sendCode(err) != mc.CodeAutomaticRepliesPaused {
		t.Fatalf("ai after a person wrote = %v", err)
	}
	e.fake.CustomerWrites(conv.ID, "Teşekkürler", nil, nil)
	e.deliverOK()
	msgs = e.messages(c)
	if last := msgs[len(msgs)-1]; last.Attrs["ai_disabled"] != true {
		t.Fatalf("paused conversation still lets the AI answer: %v", last.Attrs)
	}

	// A ClickFix agent answers; if_last_message_id is the last message seen.
	if _, err := e.post(c, conv.ID, "agent", "Kargonuz yarın gelir", nil); err != nil {
		t.Fatalf("agent send: %v", err)
	}
	sent = e.fake.Sent()
	got := sent[len(sent)-1].Request
	if got.Sender.Kind != mc.SenderAgent || got.Sender.Name == "" || got.IfLastMessageID != e.fake.Conversation(conv.ID).LastMessageID && got.IfLastMessageID == "" {
		t.Fatalf("agent send = %+v", got)
	}
	e.deliverOK()
	if msgs := e.messages(c); len(msgs) != 6 {
		t.Fatalf("messages after our own message.sent = %+v, want 6 (the refused automatic reply stays)", msgs)
	}
}

func TestConversationAdvancedAndStatuses(t *testing.T) {
	e := newEnv(t)
	n1 := number("+905321111111")
	c := e.active("ayse", workspace("Ayşe Ltd"), n1)
	conv := e.fake.NewConversation(n1.ID, mc.Contact{Name: "Zeynep"})
	e.fake.CustomerWrites(conv.ID, "Merhaba", nil, nil)
	e.deliverOK()

	// Someone answered in Messora and ClickFix has not seen it yet.
	e.fake.PanelAgentWrites(conv.ID, "Ayşe", "Ben bakıyorum")
	_, err := e.post(c, conv.ID, "agent", "Cevap", nil)
	if sendCode(err) != "conversation_advanced" || !strings.Contains(err.Error(), "Ayşe az önce yanıtladı") {
		t.Fatalf("advanced = %v", err)
	}
	// Her message arrives; sending again ("Yine de gönder") now goes out.
	e.deliverOK()

	// A status for a message ClickFix does not have yet is asked again.
	missing := uuid.NewString()
	e.fake.Event(c.ConnectionID.String(), "message.status", mc.Status{MessageID: missing, ConversationID: conv.ID, PhoneNumberID: n1.ID, Status: "delivered"})
	if codes := e.deliver(); len(codes) != 1 || codes[0] != http.StatusInternalServerError {
		t.Fatalf("early status = %v", codes)
	}
	// Once the message is there, the status applies.
	res, err := e.post(c, conv.ID, "agent", "İkinci deneme", nil)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	e.deliverOK()
	e.fake.Event(c.ConnectionID.String(), "message.status", mc.Status{MessageID: res.ExternalID, ConversationID: conv.ID, PhoneNumberID: n1.ID, Status: "read"})
	e.deliverOK()
	var status string
	if err := e.pool.QueryRow(e.ctx, "SELECT status FROM messages WHERE organization_id = $1 AND external_id = $2", c.OrganizationID, res.ExternalID).Scan(&status); err != nil || status != "read" {
		t.Fatalf("status = %q %v", status, err)
	}
}

func (e *env) status(c db.MessoraConnection, messoraConv string) string {
	e.t.Helper()
	return e.conversation(c, messoraConv).Status
}

// §11.7: a close in one app closes the other once, and never loops.
func TestCloseAndReopenDoNotLoop(t *testing.T) {
	e := newEnv(t)
	n1 := number("+905321111111")
	c := e.active("ayse", workspace("Ayşe Ltd"), n1)
	conv := e.fake.NewConversation(n1.ID, mc.Contact{Name: "Zeynep"})
	e.fake.CustomerWrites(conv.ID, "Merhaba", nil, nil)
	e.deliverOK()
	cf := e.conversation(c, conv.ID)

	// Closed in ClickFix: the status consumer tells Messora.
	resolved := "resolved"
	if _, err := e.convs.Update(e.ctx, convusecase.UpdateInput{OrganizationID: c.OrganizationID, ConversationUUID: cf.Uuid, Actor: convusecase.Actor{Name: "Test"}, Status: &resolved}); err != nil {
		t.Fatal(err)
	}
	change := channels.StatusChange{EventID: uuid.New(), ConversationUUID: cf.Uuid, ThreadID: conv.ID, From: "open", To: "resolved"}
	if err := e.adapter.NotifyStatus(e.ctx, e.inst(c), change); err != nil {
		t.Fatal(err)
	}
	// A redelivered status event is the same request (Idempotency-Key).
	if err := e.adapter.NotifyStatus(e.ctx, e.inst(c), change); err != nil {
		t.Fatal(err)
	}
	if !e.fake.Conversation(conv.ID).Closed {
		t.Fatal("not closed in Messora")
	}
	// Messora's conversation.closed names this connection and is skipped.
	e.deliverOK()
	if got := e.status(c, conv.ID); got != "resolved" {
		t.Fatalf("status = %s", got)
	}

	// The customer writes again: Messora reopens, ClickFix follows.
	e.fake.CustomerWrites(conv.ID, "Bir sorum daha var", nil, nil)
	e.deliverOK()
	if got := e.status(c, conv.ID); got != "open" {
		t.Fatalf("status after the customer wrote = %s", got)
	}

	// Closed in Messora's panel: ClickFix follows, and telling Messora
	// back changes nothing there, so no event comes back.
	e.fake.PanelCloses(conv.ID)
	e.deliverOK()
	if got := e.status(c, conv.ID); got != "resolved" {
		t.Fatalf("status after a panel close = %s", got)
	}
	back := channels.StatusChange{EventID: uuid.New(), ConversationUUID: cf.Uuid, ThreadID: conv.ID, From: "open", To: "resolved"}
	if err := e.adapter.NotifyStatus(e.ctx, e.inst(c), back); err != nil {
		t.Fatal(err)
	}
	if n := e.fake.Pending(); n != 0 {
		t.Fatalf("close looped: %d events queued", n)
	}
}

// §11.6: a 401 disconnects the channel and says so.
func TestUnauthorizedSendDisconnects(t *testing.T) {
	e := newEnv(t)
	n1 := number("+905321111111")
	c := e.active("ayse", workspace("Ayşe Ltd"), n1)
	conv := e.fake.NewConversation(n1.ID, mc.Contact{Name: "Zeynep"})
	e.fake.CustomerWrites(conv.ID, "Merhaba", nil, nil)
	e.deliverOK()
	e.fake.Revoke(c.ConnectionID.String(), "disconnected") // its event is not delivered
	_, err := e.post(c, conv.ID, "agent", "Merhaba", nil)
	if sendCode(err) != "disconnected" || !strings.Contains(err.Error(), "Bağlantı koptu") {
		t.Fatalf("send = %v", err)
	}
	if got := e.connection(c.Uuid.String()); got.Status == messora.StatusActive {
		t.Fatalf("connection still %s", got.Status)
	}
}

func TestOptOutCampaignAndDeletion(t *testing.T) {
	e := newEnv(t)
	n1 := number("+905321111111")
	n1.AIReplies, n1.Automations = mc.OwnerClickFix, mc.OwnerClickFix
	c := e.active("ayse", workspace("Ayşe Ltd"), n1)
	conv := e.fake.NewConversation(n1.ID, mc.Contact{Name: "Zeynep Kaya", Phone: "+905551112233"})

	// A customer answers a campaign: the campaign message is shown first.
	camp := &mc.Campaign{ID: uuid.NewString(), Name: "Yılbaşı", MessageID: uuid.NewString(), SentAt: time.Now().Add(-time.Hour), Text: "%20 indirim"}
	e.fake.CustomerWrites(conv.ID, "Detay alabilir miyim?", nil, camp)
	e.deliverOK()
	msgs := e.messages(c)
	if len(msgs) != 2 || msgs[0].Content != "%20 indirim" || msgs[0].Direction != "out" || msgs[0].Attrs["author_name"] != "Messora · Kampanya: Yılbaşı" {
		t.Fatalf("campaign = %+v", msgs)
	}
	if msgs[1].Attrs["ai_disabled"] != false || msgs[1].Attrs["campaign"] == nil {
		t.Fatalf("answer = %+v", msgs[1])
	}

	// Opted out: no automatic message, and the next message says so.
	e.fake.ContactEvent(conv.ID, "contact.opted_out")
	e.deliverOK()
	if _, err := e.post(c, conv.ID, "bot", "otomatik", map[string]any{"auto_reply": "ack"}); sendCode(err) != mc.CodeContactOptedOut {
		t.Fatalf("automatic send to an opted-out contact = %v", err)
	}
	e.fake.CustomerWrites(conv.ID, "Yine ben", nil, nil)
	e.deliverOK()
	msgs = e.messages(c)
	if last := msgs[len(msgs)-1]; last.Attrs["ai_disabled"] != true || last.Attrs["automation_disabled"] != true {
		t.Fatalf("opted-out message = %v", last.Attrs)
	}

	// Deleted in Messora: name, phone and texts go; the record stays.
	e.fake.ContactEvent(conv.ID, "contact.deleted")
	e.deliverOK()
	var leftover int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM messages WHERE organization_id = $1 AND channel_instance_id = $2
		AND (content LIKE '%Detay%' OR content LIKE '%Yine%')`, c.OrganizationID, c.ChannelInstanceID).Scan(&leftover); err != nil || leftover != 0 {
		t.Fatalf("message texts left = %d %v", leftover, err)
	}
	var names int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM contacts WHERE organization_id = $1 AND (name LIKE '%Zeynep%' OR phone = '+905551112233')`, c.OrganizationID).Scan(&names); err != nil || names != 0 {
		t.Fatalf("contacts left = %d %v", names, err)
	}
	var convs int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM conversations WHERE organization_id = $1 AND channel_instance_id = $2`, c.OrganizationID, c.ChannelInstanceID).Scan(&convs); err != nil || convs != 1 {
		t.Fatalf("conversations = %d %v", convs, err)
	}
}

// §11.8: two workspaces each reach their own connection.
func TestTwoWorkspacesRouteToTheirConnection(t *testing.T) {
	e := newEnv(t)
	n1, n2 := number("+905321111111"), number("+905322222222")
	c1 := e.active("ayse", workspace("Ayşe Ltd"), n1)
	c2 := e.active("ayse", workspace("Ayşe Şube"), n2)
	a := e.fake.NewConversation(n1.ID, mc.Contact{Name: "A"})
	b := e.fake.NewConversation(n2.ID, mc.Contact{Name: "B"})
	e.fake.CustomerWrites(a.ID, "bir", nil, nil)
	e.fake.CustomerWrites(b.ID, "iki", nil, nil)
	e.deliverOK()
	if m1, m2 := e.messages(c1), e.messages(c2); len(m1) != 1 || m1[0].Content != "bir" || len(m2) != 1 || m2[0].Content != "iki" {
		t.Fatalf("routing: %+v / %+v", m1, m2)
	}
	if _, err := e.post(c2, b.ID, "agent", "cevap", nil); err != nil {
		t.Fatal(err)
	}
	sent := e.fake.Sent()
	if last := sent[len(sent)-1]; last.ConnectionID != c2.ConnectionID.String() || last.ConversationID != b.ID {
		t.Fatalf("sent via %s to %s", last.ConnectionID, last.ConversationID)
	}
}

func file(name, contentType string) channels.OutboundAttachment {
	return channels.OutboundAttachment{Filename: name, ContentType: contentType, Open: func(context.Context) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("data")), nil
	}}
}

// Files follow Messora's rules for replies: the real Content-Type on the
// upload, a file name only on documents, no stickers, the text as the first
// file's caption.
func TestSendFiles(t *testing.T) {
	e := newEnv(t)
	n1 := number("+905321111111")
	c := e.active("ayse", workspace("Ayşe Ltd"), n1)
	conv := e.fake.NewConversation(n1.ID, mc.Contact{Name: "Zeynep"})
	e.fake.CustomerWrites(conv.ID, "Merhaba", nil, nil)
	e.deliverOK()
	_, err := e.postFiles(c, conv.ID, "agent", "Fatura ekte", nil, []channels.OutboundAttachment{
		file("foto.jpg", "application/octet-stream"),
		file("fatura.pdf", "application/pdf"),
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	sent := e.fake.Sent()
	if len(sent) != 2 {
		t.Fatalf("sends = %d", len(sent))
	}
	img, doc := sent[0].Request, sent[1].Request
	if img.Type != "image" || img.Media.Filename != "" || img.Media.Caption != "Fatura ekte" {
		t.Fatalf("image = %+v", img.Media)
	}
	if doc.Type != "document" || doc.Media.Filename != "fatura.pdf" || doc.Media.Caption != "" {
		t.Fatalf("document = %+v", doc.Media)
	}
	if sent[0].IdempotencyKey == sent[1].IdempotencyKey {
		t.Fatal("files share an Idempotency-Key")
	}
	// WhatsApp takes only JPEG and PNG images: WebP and GIF are refused
	// before anything is uploaded.
	for _, f := range []channels.OutboundAttachment{file("cikartma.webp", "image/webp"), file("animasyon.gif", "")} {
		if _, err := e.postFiles(c, conv.ID, "agent", "", nil, []channels.OutboundAttachment{f}); sendCode(err) != "unsupported_file" || !strings.Contains(err.Error(), "JPEG ya da PNG") {
			t.Fatalf("%s: %v", f.Filename, err)
		}
	}
	if got := len(e.fake.Sent()); got != 2 {
		t.Fatalf("refused files were sent: %d", got)
	}
}
