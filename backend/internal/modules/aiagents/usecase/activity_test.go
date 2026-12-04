package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/repository"
)

func TestOutcome(t *testing.T) {
	for _, tc := range []struct {
		status, reason, code, outcome string
		notified                      bool
	}{
		{"completed", model.ReasonAnswered, "answered", model.OutcomeAnswered, false},
		{"completed", model.ReasonQuestion, "question", model.OutcomeAsked, false},
		{"handoff", model.ReasonPartial + model.HandoffNoticeSent, "partial", model.OutcomePartial, true},
		{"handoff", model.ReasonNoSource, "no_source", model.OutcomeHandoff, false},
		{"handoff", model.ReasonUnavailable + model.HandoffNoticeSent, "unavailable", model.OutcomeFailed, true},
		{"handoff", model.ReasonOutsideBusinessHours, "outside_hours", model.OutcomeUninvolved, false},
		{"handoff", "a reason nobody knows", "other", model.OutcomeHandoff, false},
		{"draft", "", "draft_ready", model.OutcomeDraft, false},
		{"unknown", "", "interrupted", model.OutcomeFailed, false},
		{"running", "", "running", model.OutcomeRunning, false},
	} {
		code, outcome, notified := model.Outcome(tc.status, tc.reason)
		if code != tc.code || outcome != tc.outcome || notified != tc.notified {
			t.Errorf("%s %q: %s %s %v", tc.status, tc.reason, code, outcome, notified)
		}
	}
}

// The status page names one state, and an AI that fails again and again is
// an outage even when it is switched on (CF-263).
func TestActivityReport(t *testing.T) {
	ctx := context.Background()
	engine, _, org, actor := agentCoreFixture(t)
	pool := engine.Repo.Billing.Pool
	svc := New(&repository.Store{Repository: engine.Repo.Billing}, engine, nil)
	state := func(want string) ActivityReport {
		t.Helper()
		out, err := svc.Activity(ctx, org)
		if err != nil || out.State != want {
			t.Fatalf("state %q want %q (%v)", out.State, want, err)
		}
		return out
	}
	state(StateOff)
	saveConfig(t, svc, org, actor, nil)
	state(StateNoChannels)
	if _, err := pool.Exec(ctx, "INSERT INTO channel_instances(organization_id,channel_type,name) VALUES($1,'whatsapp','Destek')", org); err != nil {
		t.Fatal(err)
	}
	state(StateLive)

	c, _ := conversationFixture(t, engine, org)
	job := func(status, reason string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `WITH m AS (INSERT INTO messages(organization_id,conversation_id,direction,sender_type,sender_contact_id,kind,status,content)
			VALUES($1,$2,'in','contact',$3,'text','received','soru') RETURNING id)
			INSERT INTO ai_agent_jobs(organization_id,conversation_id,message_id,task,status,reason,result) SELECT $1,$2,m.id,'reply',$4,$5,'{"summary":"Kargo süresi"}' FROM m`,
			org, c.ID, c.ContactID, status, reason); err != nil {
			t.Fatal(err)
		}
	}
	job("completed", model.ReasonAnswered)
	job("handoff", model.ReasonNoSource+model.HandoffNoticeSent)
	job("handoff", model.ReasonUnavailable)
	job("handoff", model.ReasonUnavailable)
	out := state(StateLive)
	if out.FailingSince != nil || out.Outcomes[model.OutcomeAnswered] != 1 || out.Outcomes[model.OutcomeFailed] != 2 || out.Reasons["no_source"] != 1 || len(out.Items) != 4 {
		t.Fatalf("report %+v", out)
	}
	if last := out.Items[3]; last.Summary != "Kargo süresi" || last.ConversationUUID != c.Uuid || last.ReasonCode != "answered" {
		t.Fatalf("item %+v", last)
	}
	// A message a person owns neither ends nor causes the outage.
	job("handoff", "Human owns the conversation or conversation is closed")
	job("handoff", model.ReasonUsageLimit)
	out = state(StateFailing)
	if out.FailingCode != "credits" || out.FailingSince == nil || time.Since(*out.FailingSince) > time.Minute {
		t.Fatalf("outage %+v", out)
	}
	job("draft", "Agent review required")
	state(StateLive)
	saveConfig(t, svc, org, actor, func(cfg *model.Config) { cfg.Mode = "draft" })
	state(StateDraft)
	if _, err := pool.Exec(ctx, "UPDATE ai_policies SET enabled = FALSE WHERE organization_id = $1", org); err != nil {
		t.Fatal(err)
	}
	state(StatePolicyOff)
}
