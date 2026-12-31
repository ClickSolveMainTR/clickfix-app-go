package usecase

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/repository"
)

// MCF-14: the shadow log speaks only when the rule and the owner disagree.
func TestOwnerMismatchLog(t *testing.T) {
	ctx := context.Background()
	engine, org, actor, _ := fastFixture(t, &taskFake{})
	conv, _ := conversationFixture(t, engine, org)
	svc := New(&repository.Store{Repository: engine.Repo.Billing}, engine, nil)
	set := func(sql string, args ...any) {
		t.Helper()
		if _, err := engine.Repo.Billing.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	check := func(name string, want bool) {
		t.Helper()
		buf.Reset()
		svc.checkOwner(ctx, org, conv.ID)
		if got := strings.Contains(buf.String(), "ai_owner_mismatch"); got != want {
			t.Errorf("%s: logged %t, want %t (%s)", name, got, want, buf.String())
		}
		if strings.Contains(buf.String(), "Question") {
			t.Errorf("%s: message text in the log", name)
		}
	}
	owner := func(o string) { set("UPDATE conversations SET owner_type=$2 WHERE id=$1", conv.ID, o) }
	check("nobody", false)
	owner("ai")
	check("the AI's", false)
	owner("human")
	check("a person's by the owner only", true)
	set("UPDATE conversations SET assignee_user_id=$2 WHERE id=$1", conv.ID, actor)
	check("assigned", false)
	set("UPDATE conversations SET assignee_user_id=NULL WHERE id=$1", conv.ID)
	set("INSERT INTO messages(organization_id,conversation_id,direction,sender_type,status,content) VALUES($1,$2,'out','agent','sent','Question answered')", org, conv.ID)
	check("a person wrote", false)
	owner("ai")
	check("a person wrote, the AI owns", true)
	set("UPDATE conversations SET status='resolved' WHERE id=$1", conv.ID)
	check("resolved", false)
}
