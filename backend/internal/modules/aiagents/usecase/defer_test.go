package usecase

import (
	"context"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/autoreply"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/repository"
	coremodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/model"
	core "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/queue"
	"github.com/google/uuid"
)

// busyEngine is a core whose AI call limit is reached for the next busy runs
// of a task.
type busyEngine struct {
	*core.Service
	task string
	busy atomic.Int32
}

func (e *busyEngine) RunAgent(ctx context.Context, org, actor int64, in coremodel.RunInput, options core.AgentOptions) (core.RunResult, error) {
	if in.Task == e.task && e.busy.Add(-1) >= 0 {
		return core.RunResult{}, coremodel.ErrConcurrency
	}
	return e.Service.RunAgent(ctx, org, actor, in, options)
}

type countingBot struct{ calls atomic.Int32 }

func (b *countingBot) PostAI(context.Context, int64, uuid.UUID, string, int32) (uuid.UUID, error) {
	b.calls.Add(1)
	return uuid.New(), nil
}

// MCF-11: with every AI call of the organization in use the message goes back
// to the queue: no handoff, no notice, no job left behind. The retry answers.
func TestFullCallLimitDefersTheReply(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		task       string
		categories []string
	}{
		"reply":                           {task: "reply"},
		"triage that the reply waits for": {task: "triage", categories: []string{"orders"}},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &taskFake{triage: triageJSON}
			service, org, actor, chunk := fastFixture(t, fake)
			fake.reply = groundedReply(chunk)
			_, msg := conversationFixture(t, service, org)
			engine := &busyEngine{Service: service, task: tc.task}
			engine.busy.Store(2)
			bot, poster := &textBot{}, &textPoster{pool: service.Repo.Billing.Pool}
			svc := New(&repository.Store{Repository: service.Repo.Billing}, engine, bot)
			svc.Notices = autoreply.New(service.Repo.Billing.Q, poster, nil, nil, nil)
			saveConfig(t, svc, org, actor, func(cfg *model.Config) { cfg.TriageEnabled, cfg.Categories = true, tc.categories })
			jobs := func() (n int) {
				if err := service.Repo.Billing.Pool.QueryRow(ctx, "SELECT count(*) FROM ai_agent_jobs WHERE message_id=$1", msg.ID).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			for range 2 {
				if err := svc.Inbound(ctx, org, msg.Uuid); !queue.IsDeferral(err) {
					t.Fatalf("not deferred: %v", err)
				}
				if jobs() != 0 || len(bot.texts) != 0 || len(poster.texts) != 0 || len(fake.order) != 0 {
					t.Fatalf("a deferred message left %d jobs, answers %q, notices %q, model calls %v", jobs(), bot.texts, poster.texts, fake.order)
				}
			}
			if err := svc.Inbound(ctx, org, msg.Uuid); err != nil {
				t.Fatal(err)
			}
			if len(bot.texts) != 1 || len(poster.texts) != 0 || jobs() != 2 {
				t.Fatalf("answers %q, notices %q, jobs %d", bot.texts, poster.texts, jobs())
			}
		})
	}
}

// Past the limit the customer is handed to a person and hears about it.
func TestOldMessageIsHandedOffInsteadOfDeferred(t *testing.T) {
	ctx := context.Background()
	fake := &taskFake{}
	service, org, actor, chunk := fastFixture(t, fake)
	fake.reply = groundedReply(chunk)
	_, msg := conversationFixture(t, service, org)
	if _, err := service.Repo.Billing.Pool.Exec(ctx, "UPDATE messages SET created_at=now()-interval '61 seconds' WHERE id=$1", msg.ID); err != nil {
		t.Fatal(err)
	}
	engine := &busyEngine{Service: service, task: "reply"}
	engine.busy.Store(1)
	bot, poster := &textBot{}, &textPoster{pool: service.Repo.Billing.Pool}
	svc := New(&repository.Store{Repository: service.Repo.Billing}, engine, bot)
	svc.Notices = autoreply.New(service.Repo.Billing.Q, poster, nil, nil, nil)
	saveConfig(t, svc, org, actor, nil)
	if err := svc.Inbound(ctx, org, msg.Uuid); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := service.Repo.Billing.Pool.QueryRow(ctx, "SELECT status FROM ai_agent_jobs WHERE message_id=$1 AND task='reply'", msg.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "handoff" || len(bot.texts) != 0 || len(poster.texts) != 1 {
		t.Fatalf("status %s, answers %q, notices %q", status, bot.texts, poster.texts)
	}
}

// Workers that get the same message at once, while jobs are given back and
// claimed again, send one answer between them.
func TestDeferredMessageIsAnsweredOnce(t *testing.T) {
	ctx := context.Background()
	fake := &taskFake{}
	service, org, actor, chunk := fastFixture(t, fake)
	fake.reply = groundedReply(chunk)
	_, msg := conversationFixture(t, service, org)
	engine := &busyEngine{Service: service, task: "reply"}
	engine.busy.Store(6)
	bot := &countingBot{}
	svc := New(&repository.Store{Repository: service.Repo.Billing}, engine, bot)
	saveConfig(t, svc, org, actor, nil)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
				err := svc.Inbound(ctx, org, msg.Uuid)
				if err == nil {
					return
				}
				if !queue.IsDeferral(err) {
					t.Error(err)
					return
				}
			}
			t.Error("deferred for ever")
		})
	}
	wg.Wait()
	if got := bot.calls.Load(); got != 1 {
		t.Fatalf("%d answers", got)
	}
}
