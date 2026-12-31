package usecase

import (
	"context"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/repository"
	coremodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/model"
	core "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/usecase"
	deptusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/deptscope"
)

// routeEngine records the AI runs of a message in order. It answers the
// department prediction with the first department and leaves the rest to core.
type routeEngine struct {
	*core.Service
	order  []string
	inputs []string
	scope  deptscope.Scope
}

func (e *routeEngine) RunAgent(ctx context.Context, org, actor int64, in coremodel.RunInput, options core.AgentOptions) (core.RunResult, error) {
	if options.Instructions == departmentInstructions {
		e.order, e.inputs = append(e.order, "department"), append(e.inputs, in.Input)
		return core.RunResult{Result: ai.Result{Text: `{"department":"d1","confidence":0.95,"reason":"kargo"}`}}, nil
	}
	e.order = append(e.order, in.Task)
	if in.Task == "reply" {
		e.scope, _ = deptscope.From(ctx)
	}
	return e.Service.RunAgent(ctx, org, actor, in, options)
}

// MCF-12: which organizations pay for a department prediction before the
// answer, with the real department rules.
func TestDepartmentPredictionBeforeTheReply(t *testing.T) {
	ctx := context.Background()
	const (
		plain        = "INSERT INTO departments(organization_id,name,sort_order) VALUES($1,'Satış',1),($1,'Destek',2)"
		instructions = "INSERT INTO departments(organization_id,name,sort_order,ai_instructions) VALUES($1,'Satış',1,'Kısa yaz.'),($1,'Destek',2,'')"
		single       = "INSERT INTO departments(organization_id,name,ai_instructions) VALUES($1,'Satış','Kısa yaz.')"
	)
	for name, tc := range map[string]struct {
		departments string
		categories  []string
		want        string
		scoped      bool
	}{
		"no difference between departments": {departments: plain, want: "reply,department"},
		"no difference, triage in front":    {departments: plain, categories: []string{"orders"}, want: "triage,reply,department"},
		"own instructions":                  {departments: instructions, want: "department,reply", scoped: true},
		"only department":                   {departments: single, want: "reply", scoped: true},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &taskFake{triage: triageJSON}
			service, org, actor, chunk := fastFixture(t, fake)
			fake.reply = groundedReply(chunk)
			pool := service.Repo.Billing.Pool
			if _, err := pool.Exec(ctx, tc.departments, org); err != nil {
				t.Fatal(err)
			}
			conv, msg := conversationFixture(t, service, org)
			engine := &routeEngine{Service: service}
			bot := &textBot{}
			svc := New(&repository.Store{Repository: service.Repo.Billing}, engine, bot)
			departments := deptusecase.New(pool, service.Repo.Billing.Q)
			departments.Classifier, svc.Departments = svc, departments
			saveConfig(t, svc, org, actor, func(cfg *model.Config) {
				cfg.TriageEnabled, cfg.Categories = len(tc.categories) > 0, tc.categories
			})
			if err := svc.Inbound(ctx, org, msg.Uuid); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(engine.order, ","); got != tc.want || len(bot.texts) != 1 {
				t.Fatalf("runs %q, answers %q", got, bot.texts)
			}
			// The reply reads its own department's knowledge, or none but the
			// organization's when the department was not known yet.
			if !engine.scope.Restrict || (len(engine.scope.Departments) == 1) != tc.scoped {
				t.Fatalf("scope of the reply = %+v", engine.scope)
			}
			after, err := service.Repo.Billing.Q.GetConversationByID(ctx, db.GetConversationByIDParams{OrganizationID: org, ID: conv.ID})
			if err != nil || !after.DepartmentID.Valid {
				t.Fatalf("department = %+v %v", after.DepartmentID, err)
			}
			// The prediction reads the question, not the transcript.
			for _, in := range engine.inputs {
				if strings.Contains(in, "contact:") || !strings.Contains(in, "Question from") {
					t.Fatalf("input %q", in)
				}
			}
		})
	}
}
