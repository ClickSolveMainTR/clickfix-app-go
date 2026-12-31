package usecase

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	agentmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
)

// ownerFixture can also post for the AI.
func ownerFixture(t *testing.T) linkFixture {
	t.Helper()
	f := newLinkFixture(t)
	f.svc = New(repository.New(f.pool, db.New(f.pool)), aiTestInstances{instance: f.test}, nil).WithQueue(&aiSendQueue{})
	cfg := agentmodel.DefaultConfig()
	cfg.Mode, cfg.Channels = "autonomous", []string{"test"}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, "INSERT INTO ai_agent_configs(organization_id,config) VALUES($1,$2)", f.org, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO organization_members(organization_id,user_id,role_id)
		SELECT $1,$2,id FROM roles WHERE scope='tenant' AND organization_id IS NULL AND slug='agent'`, f.org, f.agent.ID); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f linkFixture) postAI(ctx context.Context, conv db.Conversation) error {
	var trigger uuid.UUID
	if err := f.pool.QueryRow(ctx, "SELECT uuid FROM messages WHERE conversation_id=$1 AND direction='in' ORDER BY id DESC LIMIT 1", conv.ID).Scan(&trigger); err != nil {
		return err
	}
	_, err := f.svc.PostAI(ctx, f.org, trigger, "Merhaba", 1)
	return err
}

func (f linkFixture) postAgent(ctx context.Context, conv db.Conversation, private bool) error {
	_, err := f.svc.Post(ctx, PostInput{OrganizationID: f.org, ConversationUUID: conv.Uuid, AuthorID: f.agent.ID, AuthorUUID: f.agent.UUID, Content: "Buyurun", Private: private})
	return err
}

func (f linkFixture) assign(t *testing.T, conv db.Conversation, to *uuid.UUID) {
	t.Helper()
	if _, err := f.svc.Update(context.Background(), UpdateInput{OrganizationID: f.org, ConversationUUID: conv.Uuid, Actor: f.agent, Assignee: &to}); err != nil {
		t.Fatal(err)
	}
}

func (f linkFixture) status(t *testing.T, conv db.Conversation, status string) {
	t.Helper()
	if _, err := f.svc.Update(context.Background(), UpdateInput{OrganizationID: f.org, ConversationUUID: conv.Uuid, Actor: f.agent, Status: &status}); err != nil {
		t.Fatal(err)
	}
}

// owner checks the recorded owner and that each change left one timeline
// event and one audit row.
func (f linkFixture) owner(t *testing.T, conv db.Conversation, want string, changes int) {
	t.Helper()
	var got string
	var dated bool
	if err := f.pool.QueryRow(context.Background(), "SELECT owner_type, owner_changed_at IS NOT NULL FROM conversations WHERE id=$1", conv.ID).Scan(&got, &dated); err != nil {
		t.Fatal(err)
	}
	if got != want || dated != (changes > 0) {
		t.Fatalf("owner = %s (dated %t), want %s after %d changes", got, dated, want, changes)
	}
	events := f.count(t, "SELECT count(*) FROM messages WHERE conversation_id=$1 AND content_attributes->>'event'='owner_changed'", conv.ID)
	audits := f.count(t, "SELECT count(*) FROM activity_events WHERE organization_id=$1 AND resource_uuid=$2 AND action='conversations.owner_changed'", f.org, conv.Uuid)
	if events != changes || audits != changes {
		t.Fatalf("%d timeline events and %d audit rows, want %d", events, audits, changes)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestEveryWritePathRecordsTheOwner(t *testing.T) {
	f := ownerFixture(t)
	ctx := context.Background()

	t.Run("AI, then a person, then closed and reopened", func(t *testing.T) {
		conv := f.inbound(t, "a-1", "soru 1", "")
		f.owner(t, conv, "none", 0)
		must(t, f.postAI(ctx, conv))
		f.owner(t, conv, "ai", 1)
		must(t, f.postAgent(ctx, conv, true)) // a note is not an answer
		f.owner(t, conv, "ai", 1)
		must(t, f.postAgent(ctx, conv, false))
		f.owner(t, conv, "human", 2)
		must(t, f.postAgent(ctx, conv, false))
		f.status(t, conv, "resolved")
		if again := f.inbound(t, "a-1", "soru 1b", ""); again.ID != conv.ID || again.Status != "open" {
			t.Fatalf("not reopened: %+v", again)
		}
		f.owner(t, conv, "human", 2)
	})
	t.Run("the AI keeps a reopened conversation", func(t *testing.T) {
		conv := f.inbound(t, "a-2", "soru 2", "")
		must(t, f.postAI(ctx, conv))
		f.status(t, conv, "resolved")
		f.inbound(t, "a-2", "soru 2b", "")
		f.owner(t, conv, "ai", 1)
	})
	t.Run("another app", func(t *testing.T) {
		for automatic, want := range map[bool]string{true: "none", false: "human"} {
			from := "ext-" + want
			conv := f.inbound(t, from, "soru "+from, "")
			ok, err := f.svc.RecordExternalOutbound(ctx, f.test, ExternalOutbound{Automatic: automatic, Author: "Diğer panel",
				Message: channels.InboundMessage{ExternalID: uuid.NewString(), From: channels.Sender{ExternalID: from}, Kind: "text", Text: "cevap"}})
			if err != nil || !ok {
				t.Fatalf("recorded %t, %v", ok, err)
			}
			changes := 0
			if !automatic {
				changes = 1
			}
			f.owner(t, conv, want, changes)
		}
	})
	t.Run("assigned and unassigned", func(t *testing.T) {
		conv := f.inbound(t, "a-3", "soru 3", "")
		f.assign(t, conv, &f.agent.UUID)
		f.owner(t, conv, "human", 1)
		f.assign(t, conv, nil)
		f.owner(t, conv, "none", 2)
		f.assign(t, conv, &f.agent.UUID)
		must(t, f.postAgent(ctx, conv, false))
		f.assign(t, conv, nil) // the person wrote: it stays theirs
		f.owner(t, conv, "human", 3)
	})
	t.Run("merge and split carry the owner", func(t *testing.T) {
		person, target := f.inbound(t, "m-1", "soru m1", ""), f.inbound(t, "m-2", "soru m2", "")
		must(t, f.postAgent(ctx, person, false))
		if _, err := f.svc.Merge(ctx, f.org, f.agent, target.Uuid, person.Uuid); err != nil {
			t.Fatal(err)
		}
		var owner string
		must(t, f.pool.QueryRow(ctx, "SELECT owner_type FROM conversations WHERE id=$1", target.ID).Scan(&owner))
		if owner != "human" {
			t.Fatalf("merged owner = %s", owner)
		}
		src := f.inbound(t, "s-1", "soru s1", "")
		var first uuid.UUID
		must(t, f.pool.QueryRow(ctx, "SELECT uuid FROM messages WHERE conversation_id=$1 ORDER BY id LIMIT 1", src.ID).Scan(&first))
		must(t, f.postAI(ctx, src))
		child, err := f.svc.Split(ctx, SplitInput{OrganizationID: f.org, Actor: f.agent, ConversationUUID: src.Uuid, MessageUUID: first, Following: true})
		if err != nil || child.OwnerType != "ai" {
			t.Fatalf("split owner = %s, %v", child.OwnerType, err)
		}
	})
}

// A person and the AI answer at once: whoever locks first, the person owns
// the conversation in the end.
func TestPersonWinsOverSimultaneousAIAnswer(t *testing.T) {
	f := ownerFixture(t)
	ctx := context.Background()
	for range 15 {
		conv := f.inbound(t, uuid.NewString(), "soru "+uuid.NewString(), "")
		var wg sync.WaitGroup
		var agentErr error
		wg.Add(2)
		go func() { defer wg.Done(); _ = f.postAI(ctx, conv) }() // may be refused
		go func() { defer wg.Done(); agentErr = f.postAgent(ctx, conv, false) }()
		wg.Wait()
		must(t, agentErr)
		if f.count(t, "SELECT count(*) FROM conversations WHERE id=$1 AND owner_type='human'", conv.ID) != 1 {
			t.Fatal("the person lost the conversation")
		}
	}
}

func TestOwnerBackfillIsRepeatable(t *testing.T) {
	f := ownerFixture(t)
	ctx := context.Background()
	assigned, wrote, ai, aiClosed, queued, none, live := f.inbound(t, "b-1", "b1", ""), f.inbound(t, "b-2", "b2", ""), f.inbound(t, "b-3", "b3", ""),
		f.inbound(t, "b-4", "b4", ""), f.inbound(t, "b-5", "b5", ""), f.inbound(t, "b-6", "b6", ""), f.inbound(t, "b-7", "b7", "")
	f.assign(t, assigned, &f.agent.UUID)
	must(t, f.postAgent(ctx, wrote, false))
	for _, c := range []db.Conversation{ai, aiClosed, queued, live} {
		must(t, f.postAI(ctx, c))
	}
	f.status(t, aiClosed, "resolved")
	for _, sql := range []string{
		"UPDATE messages SET status='delivered' WHERE organization_id=$1 AND sender_type='bot' AND conversation_id<>" + "(SELECT id FROM conversations WHERE organization_id=$1 AND number=5)",
		// Everything but the live one looks as before MCF-14.
		"UPDATE conversations SET owner_type='none', owner_changed_at=NULL, owner_changed_by=NULL WHERE organization_id=$1 AND number<>7",
	} {
		if _, err := f.pool.Exec(ctx, sql, f.org); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() (s string) {
		must(t, f.pool.QueryRow(ctx, "SELECT string_agg(number||':'||owner_type||':'||COALESCE(owner_changed_at::text,'-'), ' ' ORDER BY number) FROM conversations WHERE organization_id=$1", f.org).Scan(&s))
		return s
	}
	store := repository.New(f.pool, db.New(f.pool))
	before := snapshot()
	want := repository.OwnerCounts{Human: 2, AI: 1, None: 3}
	if got, err := store.BackfillOwners(ctx, f.org, repository.OwnerBackfill{Batch: 2}); err != nil || got != want || snapshot() != before {
		t.Fatalf("dry run = %+v, %v", got, err)
	}
	want.Written = 3
	if got, err := store.BackfillOwners(ctx, f.org, repository.OwnerBackfill{Batch: 2, Apply: true}); err != nil || got != want {
		t.Fatalf("backfill = %+v, %v", got, err)
	}
	for conv, owner := range map[int64]string{assigned.ID: "human", wrote.ID: "human", ai.ID: "ai", aiClosed.ID: "none", queued.ID: "none", none.ID: "none", live.ID: "ai"} {
		if f.count(t, "SELECT count(*) FROM conversations WHERE id=$1 AND owner_type=$2", conv, owner) != 1 {
			t.Fatalf("conversation %d is not %s: %s", conv, owner, snapshot())
		}
	}
	after := snapshot()
	if got, err := store.BackfillOwners(ctx, f.org, repository.OwnerBackfill{Batch: 2, Apply: true}); err != nil || got.Written != 0 || snapshot() != after {
		t.Fatalf("second run = %+v, %v\n%s\n%s", got, err, after, snapshot())
	}
}
