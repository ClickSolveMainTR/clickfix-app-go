package usecase

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/autoreply"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
)

// MCF-16: the brief is optional in the model's answer.
func TestReplySchemaTakesTheBriefOrNot(t *testing.T) {
	for name, raw := range map[string]string{
		"without": `{"reply":"a","summary":"b","confidence":1,"handoff":false,"citation_ids":[]}`,
		"null":    `{"reply":"a","summary":"b","confidence":1,"handoff":false,"citation_ids":[],"team_need":null,"team_next_step":null,"team_reason":null}`,
		"with":    `{"reply":"a","summary":"b","confidence":1,"handoff":true,"citation_ids":[],"team_need":"n","team_next_step":"s","team_reason":"r"}`,
	} {
		if err := ai.ValidateJSON(replySchema, []byte(raw)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		got, err := parseReply(raw)
		if err != nil || got.Text != "a" || (got.Need == "n" && got.NextStep == "s" && got.HandoffReason == "r") != (name == "with") {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// A structured answer is written in the alphabetical order of its names: the
// decision and the customer's reply come before the brief.
func TestTheBriefIsWrittenLast(t *testing.T) {
	names := slices.Sorted(maps.Keys(replySchema["properties"].(map[string]any)))
	if want := []string{"citation_ids", "confidence", "handoff", "reply", "summary", "team_need", "team_next_step", "team_reason"}; !slices.Equal(names, want) {
		t.Fatalf("written in the order %q", names)
	}
}

func TestHandoffBriefIsBoundedAndMasked(t *testing.T) {
	in := model.Reply{Text: "x", Need: "  İade\nistiyor, alice@example.com ", NextStep: strings.Repeat("ş", 900), HandoffReason: "\n"}
	got := handoffBrief(in, true)
	if strings.Contains(got.Need, "alice") || !strings.HasPrefix(got.Need, "İade istiyor,") || len([]rune(got.NextStep)) != maxBrief || got.HandoffReason != "" || got.Text != "x" {
		t.Fatalf("brief = %+v", got)
	}
	if got = handoffBrief(in, false); got.Need+got.NextStep+got.HandoffReason != "" {
		t.Fatalf("an answer kept a brief: %+v", got)
	}
}

// The brief is stored for the teammate and appears in nothing the customer
// reads; an answer stores none.
func TestHandoffBriefStaysInside(t *testing.T) {
	ctx := context.Background()
	brief := model.Reply{Need: "NEED iade", NextStep: "STEP iadeyi başlatın", HandoffReason: "WHY yetki yok"}
	for name, handoff := range map[string]bool{"handoff": true, "answer": false} {
		t.Run(name, func(t *testing.T) {
			fake := &taskFake{}
			engine, org, actor, chunk := fastFixture(t, fake)
			reply := brief
			reply.Text, reply.Summary, reply.Confidence, reply.Handoff = "İade talebinizi anladım. Sipariş numaranızı paylaşır mısınız?", "iade", 0.9, handoff
			reply.Citations = []uuid.UUID{}
			if !handoff {
				reply.Text, reply.Citations = "Kargonuz 2 iş günü içinde teslim edilir.", []uuid.UUID{chunk}
			}
			raw, _ := json.Marshal(map[string]any{"reply": reply.Text, "summary": reply.Summary, "confidence": reply.Confidence, "handoff": handoff,
				"citation_ids": reply.Citations, "team_need": reply.Need, "team_next_step": reply.NextStep, "team_reason": reply.HandoffReason})
			fake.reply = func(context.Context, ai.Request, int) (ai.Result, error) { return ai.Result{Text: string(raw)}, nil }
			_, msg := conversationFixture(t, engine, org)
			bot, poster := &textBot{}, &textPoster{pool: engine.Repo.Billing.Pool}
			svc := New(&repository.Store{Repository: engine.Repo.Billing}, engine, bot)
			svc.Notices = autoreply.New(engine.Repo.Billing.Q, poster, nil, nil, nil)
			saveConfig(t, svc, org, actor, nil)
			if err := svc.Inbound(ctx, org, msg.Uuid); err != nil {
				t.Fatal(err)
			}
			sent := strings.Join(append(bot.texts, poster.texts...), "\n")
			if sent == "" || strings.Contains(sent, "NEED") || strings.Contains(sent, "STEP") || strings.Contains(sent, "WHY") {
				t.Fatalf("the customer read %q", sent)
			}
			var stored []byte
			if err := engine.Repo.Billing.Pool.QueryRow(ctx, "SELECT result FROM ai_agent_jobs WHERE message_id=$1 AND task='reply'", msg.ID).Scan(&stored); err != nil {
				t.Fatal(err)
			}
			var got model.Reply
			if err := json.Unmarshal(stored, &got); err != nil {
				t.Fatal(err)
			}
			want := model.Reply{}
			if handoff {
				want = brief
			}
			if got.Need != want.Need || got.NextStep != want.NextStep || got.HandoffReason != want.HandoffReason {
				t.Fatalf("stored %s", stored)
			}
		})
	}
}
