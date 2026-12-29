package inbox_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/crypto"
	"github.com/google/uuid"
)

// emailInbox stores an e-mail inbox whose SMTP server does not exist, so a
// message that is allowed out fails for another reason than the loop guard.
func (e env) emailInbox(t *testing.T) channels.Instance {
	t.Helper()
	id := uuid.New()
	box, err := crypto.NewSecretBox("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	vault, err := channels.NewVault(box)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := vault.Seal(e.org, id, channels.Credentials{"provider": "smtp", "from_address": "destek@firma.test"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := db.New(e.pool).InsertChannelInstance(context.Background(), db.InsertChannelInstanceParams{
		Uuid: id, OrganizationID: e.org, ChannelType: channels.TypeEmail, Name: "Destek", Status: "active", CredentialsEnc: sealed, Settings: []byte("{}"),
	})
	if err != nil {
		t.Fatal(err)
	}
	inst, _, err := e.ib.Channels.Instance(context.Background(), e.org, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

// mail delivers an e-mail and returns the id and uuid of its conversation.
func (e env) mail(t *testing.T, inst channels.Instance, from string, m channels.InboundMessage) (id int64, conv uuid.UUID) {
	t.Helper()
	m.Kind, m.Text, m.At = "email", "Merhaba", time.Now()
	m.From = channels.Sender{ExternalID: from, Email: from}
	if err := e.ib.Receive(context.Background(), inst, channels.WebhookResult{Messages: []channels.InboundMessage{m}}); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(context.Background(), "SELECT c.id, c.uuid FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE m.channel_instance_id = $1 AND m.external_id = $2", inst.ID, m.ExternalID).Scan(&id, &conv); err != nil {
		t.Fatal(err)
	}
	return id, conv
}

func TestEmailThreadByReferences(t *testing.T) {
	e := setup(t)
	inst, other := e.emailInbox(t), e.emailInbox(t)
	const ali = "ali@acme.test"
	first, conv := e.mail(t, inst, ali, channels.InboundMessage{ExternalID: "<1@x>", ThreadID: "<1@x>"})
	e.mail(t, inst, ali, channels.InboundMessage{ExternalID: "<2@x>", ThreadID: "<1@x>"})

	// Names only the second message, not the root of the thread.
	if got, _ := e.mail(t, inst, ali, channels.InboundMessage{ExternalID: "<3@x>", ThreadID: "<2@x>", References: []string{"<2@x>"}}); got != first {
		t.Error("an answer to a later message opened a conversation")
	}
	// Names only a reply of the team, by the uuid in its Message-ID.
	posted, err := e.ib.Conversations.Post(context.Background(), convusecase.PostInput{OrganizationID: e.org, ConversationUUID: conv, AuthorID: e.agent, Content: "Bakıyoruz"})
	if err != nil {
		t.Fatal(err)
	}
	own := channels.InboundMessage{ExternalID: "<4@x>", ThreadID: "<cf@y>", References: []string{"<cf@y>"}, ReferenceUUIDs: []uuid.UUID{posted.Message.UUID}}
	if got, _ := e.mail(t, inst, ali, own); got != first {
		t.Error("an answer to the team opened a conversation")
	}
	// A private note is not a message anybody can answer.
	note, err := e.ib.Conversations.Post(context.Background(), convusecase.PostInput{OrganizationID: e.org, ConversationUUID: conv, AuthorID: e.agent, Content: "not", Private: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := e.mail(t, inst, ali, channels.InboundMessage{ExternalID: "<5@x>", ThreadID: "<n@y>", References: []string{"<n@y>"}, ReferenceUUIDs: []uuid.UUID{note.Message.UUID}}); got == first {
		t.Error("joined by a private note")
	}
	if got, _ := e.mail(t, inst, ali, channels.InboundMessage{ExternalID: "<6@x>", ThreadID: "<6@x>"}); got == first {
		t.Error("a new mail joined an old conversation")
	}
	// Another inbox, and another organization, know nothing of it.
	if got, _ := e.mail(t, other, ali, channels.InboundMessage{ExternalID: "<7@x>", ThreadID: "<2@x>", References: []string{"<2@x>"}, ReferenceUUIDs: own.ReferenceUUIDs}); got == first {
		t.Error("joined a conversation of another inbox")
	}
	foreign := setup(t)
	if got, _ := foreign.mail(t, foreign.emailInbox(t), ali, channels.InboundMessage{ExternalID: "<8@x>", ThreadID: "<2@x>", References: []string{"<2@x>"}, ReferenceUUIDs: own.ReferenceUUIDs}); got == first {
		t.Error("joined a conversation of another organization")
	}
}

func TestAutomaticEmailLoopStops(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	inst := e.emailInbox(t)
	// An autoresponder that opens a new conversation with every mail.
	for i := range 10 {
		conv, _ := e.mail(t, inst, "robot@acme.test", channels.InboundMessage{ExternalID: fmt.Sprintf("<l%d@x>", i), ThreadID: fmt.Sprintf("<l%d@x>", i)})
		if _, err := e.pool.Exec(ctx, "INSERT INTO messages (organization_id, conversation_id, channel_instance_id, direction, sender_type, kind, content, status) VALUES ($1, $2, $3, 'out', 'bot', 'text', 'Aldık', 'sent')", e.org, conv, inst.ID); err != nil {
			t.Fatal(err)
		}
	}
	looped := func(id uuid.UUID) bool {
		t.Helper()
		var status, reason string
		if err := e.pool.QueryRow(ctx, "SELECT status, error FROM messages WHERE uuid = $1", id).Scan(&status, &reason); err != nil {
			t.Fatal(err)
		}
		return status == "failed" && strings.HasPrefix(reason, "auto_reply_loop")
	}
	auto := func(conv int64) bool {
		t.Helper()
		id, err := e.ib.Conversations.PostAuto(ctx, e.org, conv, "ack", "Aldık")
		if err != nil {
			t.Fatal(err)
		}
		return looped(id)
	}
	robot, robotUUID := e.mail(t, inst, "robot@acme.test", channels.InboundMessage{ExternalID: "<l@x>", ThreadID: "<l@x>"})
	if !auto(robot) {
		t.Error("the loop goes on")
	}
	posted, err := e.ib.Conversations.Post(ctx, convusecase.PostInput{OrganizationID: e.org, ConversationUUID: robotUUID, AuthorID: e.agent, Content: "Merhaba"})
	if err != nil {
		t.Fatal(err)
	}
	if looped(posted.Message.UUID) {
		t.Error("a person was stopped")
	}
	if human, _ := e.mail(t, inst, "ali@acme.test", channels.InboundMessage{ExternalID: "<a@x>", ThreadID: "<a@x>"}); auto(human) {
		t.Error("another contact was stopped")
	}
	if _, err := e.pool.Exec(ctx, "UPDATE messages SET created_at = created_at - interval '2 hours' WHERE channel_instance_id = $1 AND sender_type = 'bot'", inst.ID); err != nil {
		t.Fatal(err)
	}
	if auto(robot) {
		t.Error("still stopped after an hour")
	}
}
