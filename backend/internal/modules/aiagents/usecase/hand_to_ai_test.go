package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/repository"
	convrepo "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/testchannel"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
)

type handInstances struct{ instance channels.Instance }

func (h handInstances) Instance(context.Context, int64, int64) (channels.Instance, channels.Adapter, error) {
	return h.instance, testchannel.New(), nil
}

type handQueue struct{}

func (handQueue) EnqueueSend(context.Context, int64, int64, time.Duration) error { return nil }

// handOutbox keeps the messages of the handed_to_ai events.
type handOutbox struct{ handed []any }

func (o *handOutbox) Enqueue(_ context.Context, _ pgx.Tx, ev events.Event) error {
	if ev.Name == events.ConversationsHandedToAI {
		o.handed = append(o.handed, ev.Payload["message_uuid"])
	}
	return nil
}

// handFixture is a conversation the AI really answers in: the agent service
// posts through the conversations service.
type handFixture struct {
	t      *testing.T
	fake   *taskFake
	svc    *Service
	conv   *convusecase.Service
	store  *convrepo.Store
	row    db.Conversation
	first  db.Message
	org    int64
	actor  convusecase.Actor
	outbox *handOutbox
}

func newHandFixture(t *testing.T) *handFixture {
	t.Helper()
	fake := &taskFake{}
	engine, org, actor, chunk := fastFixture(t, fake)
	fake.reply = groundedReply(chunk)
	f := &handFixture{t: t, fake: fake, org: org, outbox: &handOutbox{}}
	f.row, f.first = conversationFixture(t, engine, org)
	pool := engine.Repo.Billing.Pool
	var instance int64
	if err := pool.QueryRow(context.Background(), "INSERT INTO channel_instances(organization_id,channel_type,name,external_id) VALUES($1,'whatsapp','Test',$2) RETURNING id", org, uuid.NewString()).Scan(&instance); err != nil {
		t.Fatal(err)
	}
	f.store = convrepo.New(pool, db.New(pool))
	f.conv = convusecase.New(f.store, handInstances{channels.Instance{ID: instance, OrganizationID: org, Type: "whatsapp", Status: "active"}}, nil).WithQueue(handQueue{}).WithOutbox(f.outbox)
	f.svc = New(&repository.Store{Repository: engine.Repo.Billing}, engine, f.conv)
	f.exec("UPDATE conversations SET channel_instance_id=$2, last_inbound_at=now() WHERE id=$1", f.row.ID, instance)
	user, err := db.New(pool).GetUserByID(context.Background(), actor)
	if err != nil {
		t.Fatal(err)
	}
	f.actor = convusecase.Actor{ID: actor, UUID: user.Uuid, Name: user.Name}
	saveConfig(t, f.svc, org, actor, nil)
	return f
}

func (f *handFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.svc.Repo.Pool.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *handFixture) count(sql string, args ...any) (n int) {
	f.t.Helper()
	if err := f.svc.Repo.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// answers is how many answers of the AI the customer got.
func (f *handFixture) answers() int {
	return f.count("SELECT count(*) FROM messages WHERE conversation_id=$1 AND direction='out' AND sender_type='bot'", f.row.ID)
}

func (f *handFixture) customer(text string) db.Message {
	f.t.Helper()
	var id uuid.UUID
	if err := f.svc.Repo.Pool.QueryRow(context.Background(), `INSERT INTO messages(organization_id,conversation_id,direction,sender_type,sender_contact_id,kind,status,content)
		VALUES($1,$2,'in','contact',$3,'text','received',$4) RETURNING uuid`, f.org, f.row.ID, f.row.ContactID, text).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	msg, err := f.svc.Repo.Q.GetMessageByUUID(context.Background(), db.GetMessageByUUIDParams{OrganizationID: f.org, Uuid: id})
	if err != nil {
		f.t.Fatal(err)
	}
	return msg
}

func (f *handFixture) inbound(msg db.Message) {
	f.t.Helper()
	if err := f.svc.Inbound(context.Background(), f.org, msg.Uuid); err != nil {
		f.t.Fatal(err)
	}
}

func (f *handFixture) person(text string) {
	f.t.Helper()
	if _, err := f.conv.Post(context.Background(), convusecase.PostInput{OrganizationID: f.org, ConversationUUID: f.row.Uuid, AuthorID: f.actor.ID, AuthorUUID: f.actor.UUID, Content: text}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *handFixture) hand() error {
	return f.conv.HandToAI(context.Background(), f.org, f.actor, f.row.Uuid)
}

// deliver hands the waiting handed_to_ai events to the agent, twice: the
// queue may deliver an event again.
func (f *handFixture) deliver() int {
	f.t.Helper()
	ids := f.outbox.handed
	for _, id := range ids {
		for range 2 {
			if err := f.svc.handleEvent(context.Background(), events.Event{Name: events.ConversationsHandedToAI, TenantID: &f.org, Payload: map[string]any{"message_uuid": id}}); err != nil {
				f.t.Fatal(err)
			}
		}
	}
	return len(ids)
}

// The flag off is the behaviour before it: a person who wrote once silences
// the AI for good, whatever the recorded owner says.
func TestOwnerRuleOffKeepsTheOldRule(t *testing.T) {
	f := newHandFixture(t)
	f.person("Bakıyorum")
	f.exec("UPDATE conversations SET owner_type='ai', owner_changed_at=now() WHERE id=$1", f.row.ID)
	f.inbound(f.customer("Kargo ne zaman gelir?"))
	if f.answers() != 0 || f.fake.replies != 0 {
		t.Fatalf("the AI answered over a person (%d)", f.answers())
	}
	if err := f.hand(); !errors.Is(err, convusecase.ErrAIUnavailable) {
		t.Fatalf("handed over with the rule off: %v", err)
	}
	if d, err := f.conv.Get(context.Background(), f.org, f.actor.ID, f.row.Uuid); err != nil || d.CanHandToAI {
		t.Fatalf("offered with the rule off (%v)", err)
	}
	// Nobody wrote or is assigned: the AI answers as before.
	g := newHandFixture(t)
	g.inbound(g.first)
	if g.answers() != 1 {
		t.Fatalf("%d answers", g.answers())
	}
}

func TestHandToAIAnswersTheWaitingMessageOnce(t *testing.T) {
	ctx := context.Background()
	f := newHandFixture(t)
	if err := f.store.SetOwnerRule(ctx, f.org, true); err != nil {
		t.Fatal(err)
	}
	f.exec("INSERT INTO organization_members(organization_id,user_id,role_id) SELECT $1,$2,id FROM roles WHERE scope='tenant' AND organization_id IS NULL AND slug='agent' ON CONFLICT DO NOTHING", f.org, f.actor.ID)
	f.person("Bakıyorum")
	me := &f.actor.UUID
	if _, err := f.conv.Update(ctx, convusecase.UpdateInput{OrganizationID: f.org, ConversationUUID: f.row.Uuid, Actor: f.actor, Assignee: &me}); err != nil {
		t.Fatal(err)
	}
	waiting := f.customer("Kargo ne zaman gelir?")
	// It waited longer than the queue lets a message wait (MCF-11).
	f.exec("UPDATE messages SET created_at=now()-interval '10 minutes' WHERE id=$1", waiting.ID)
	f.inbound(waiting)
	if f.answers() != 0 {
		t.Fatal("the AI answered over the assignee")
	}
	if d, err := f.conv.Get(ctx, f.org, f.actor.ID, f.row.Uuid); err != nil || !d.CanHandToAI {
		t.Fatalf("not offered: %v", err)
	}

	for range 2 { // a double click
		if err := f.hand(); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.deliver(); n != 1 {
		t.Fatalf("%d events for one handover", n)
	}
	if f.answers() != 1 {
		t.Fatalf("%d answers to the waiting message", f.answers())
	}
	d, err := f.conv.Get(ctx, f.org, f.actor.ID, f.row.Uuid)
	if err != nil || d.OwnerType != "ai" || d.Assignee != nil || d.CanHandToAI {
		t.Fatalf("after: owner %s assignee %v offered %t (%v)", d.OwnerType, d.Assignee, d.CanHandToAI, err)
	}
	if n := f.count("SELECT count(*) FROM ai_agent_job_archive WHERE message_id=$1 AND status='handoff'", waiting.ID); n != 1 {
		t.Fatalf("%d archived jobs", n)
	}
	if n := f.count("SELECT count(*) FROM activity_events WHERE resource_uuid=$1 AND action='conversations.owner_changed' AND actor_user_id=$2 AND payload->>'to'='ai'", f.row.Uuid, f.actor.ID); n != 1 {
		t.Fatalf("%d audit rows", n)
	}

	// The AI goes on, until a person writes again.
	f.inbound(f.customer("Peki iade?"))
	if f.answers() != 2 {
		t.Fatalf("%d answers", f.answers())
	}
	f.person("Ben devralıyorum")
	f.inbound(f.customer("Teşekkürler, bir sorum daha var"))
	if f.answers() != 2 {
		t.Fatal("the AI answered over a person")
	}
}

// Nothing to answer: the AI waits for the next message.
func TestHandToAIWithoutAWaitingMessage(t *testing.T) {
	ctx := context.Background()
	f := newHandFixture(t)
	if err := f.store.SetOwnerRule(ctx, f.org, true); err != nil {
		t.Fatal(err)
	}
	f.person("Cevap verdim")
	if err := f.hand(); err != nil {
		t.Fatal(err)
	}
	if n := f.deliver(); n != 0 || f.answers() != 0 {
		t.Fatalf("%d events, %d answers", n, f.answers())
	}
	f.inbound(f.customer("Kargo ne zaman gelir?"))
	if f.answers() != 1 {
		t.Fatalf("%d answers", f.answers())
	}
	// Not where the AI does not answer, nor in a closed conversation.
	f.person("Ben bakarım")
	f.exec("UPDATE conversations SET status='resolved' WHERE id=$1", f.row.ID)
	if err := f.hand(); !errors.Is(err, convusecase.ErrInvalid) {
		t.Fatalf("resolved: %v", err)
	}
	f.exec("UPDATE conversations SET status='open' WHERE id=$1", f.row.ID)
	f.exec(`UPDATE ai_agent_configs SET config=jsonb_set(config,'{mode}','"draft"') WHERE organization_id=$1`, f.org)
	if err := f.hand(); !errors.Is(err, convusecase.ErrAIUnavailable) {
		t.Fatalf("draft mode: %v", err)
	}
}

func TestOwnerRuleNeedsTheBackfill(t *testing.T) {
	ctx := context.Background()
	f := newHandFixture(t)
	f.exec("INSERT INTO messages(organization_id,conversation_id,direction,sender_type,status,content) VALUES($1,$2,'out','agent','sent','x')", f.org, f.row.ID)
	if err := f.store.SetOwnerRule(ctx, f.org, true); !errors.Is(err, convrepo.ErrOwnersMissing) {
		t.Fatalf("went on without owners: %v", err)
	}
	if _, err := f.store.BackfillOwners(ctx, f.org, convrepo.OwnerBackfill{Apply: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetOwnerRule(ctx, f.org, true); err != nil {
		t.Fatal(err)
	}
	// Saving the settings in the panel leaves the rule alone.
	saveConfig(t, f.svc, f.org, f.actor.ID, nil)
	if cfg, _, err := f.svc.Repo.Config(ctx, f.org); err != nil || !cfg.OwnerRule {
		t.Fatalf("the rule went off with a save (%v)", err)
	}
	f.exec("DELETE FROM ai_agent_configs WHERE organization_id=$1", f.org)
	if err := f.store.SetOwnerRule(ctx, f.org, false); !errors.Is(err, convrepo.ErrNoAgentConfig) {
		t.Fatalf("no settings: %v", err)
	}
}
