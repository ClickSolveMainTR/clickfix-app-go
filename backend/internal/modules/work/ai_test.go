package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	aimodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/model"
	aiusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/usecase"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeEngine answers with Claude only and counts what reaches it.
type fakeEngine struct {
	off     string
	calls   int
	options aiusecase.AgentOptions
	input   aimodel.RunInput
	text    string // the answer
}

func (f *fakeEngine) RunAgent(_ context.Context, _, _ int64, in aimodel.RunInput, o aiusecase.AgentOptions) (aiusecase.RunResult, error) {
	if !f.Approved("", o.Providers) {
		return aiusecase.RunResult{}, ai.ErrProviderNotApproved
	}
	f.calls++
	f.options, f.input = o, in
	return aiusecase.RunResult{Result: ai.Result{Text: f.text}}, nil
}

func (f *fakeEngine) Availability(context.Context, int64) (aiusecase.Availability, error) {
	return aiusecase.Availability{Available: f.off == "", Reason: f.off}, nil
}

func (f *fakeEngine) Approved(_ string, providers []string) bool {
	return slices.Contains(providers, ai.ProviderAnthropic)
}

// TestAIGovernance covers TMS-72: the rules of the organization and the
// project, who may change them, isolation, events and audit.
func TestAIGovernance(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool, err := pgxpool.New(ctx, dsn)
	must(err)
	t.Cleanup(pool.Close)
	q := db.New(pool)
	suffix := uuid.NewString()[:8]
	// admin has tenant.work.admin, lead manages the projects, ali edits them,
	// outsider only uses the module.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "ali", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "ai-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "A", Status: "active"})
		must(err)
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "AI " + name + suffix, OwnerUserID: users["admin"].ID})
		must(err)
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "ali", "outsider"} {
		_, err := orgSvc.AddMember(ctx, orgUUIDs["a"], users[m].Uuid, "agent")
		must(err)
	}
	orgIDs := []int64{orgs["a"], orgs["b"]}
	t.Cleanup(func() {
		for _, stmt := range []string{"DELETE FROM outbox_events WHERE organization_id = ANY($1)", "DELETE FROM activity_events WHERE organization_id = ANY($1)", "DELETE FROM organizations WHERE id = ANY($1)"} {
			if _, err := pool.Exec(ctx, stmt, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	checkAudit(t, orgs["a"], "work.projects.created", "work.projects.created", "work.projects.member_set", "work.projects.member_set")

	dept, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	must(err)
	az, err := authz.New(pool, q, nil, "test")
	must(err)
	manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: dept.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}
	must(az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil))
	projects := usecase.NewProjects(pool, q, az, az)
	open := func(key, privacy string) (uuid.UUID, int64) {
		p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &privacy, OwnerDepartmentUUID: &dept.Uuid})
		must(err)
		_, _, err = projects.SetMember(ctx, orgs["a"], users["lead"].ID, p.UUID, users["ali"].Uuid, model.MemberInput{Role: authz.Editor})
		must(err)
		row, err := q.GetWorkProjectByUUID(ctx, db.GetWorkProjectByUUIDParams{OrganizationID: orgs["a"], Uuid: p.UUID})
		must(err)
		return p.UUID, row.ID
	}
	normal, normalID := open("NRM", "restricted")
	secret, secretID := open("SEC", "private")

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	engine := &fakeEngine{}
	gate := usecase.NewAI(projects, engine)
	mux := http.NewServeMux()
	module := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: true, orgs["b"]: true}})
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	rec := activity.NewRecorder(q, nil)
	work.RegisterAIRoutes(mux, module, handler.NewAI(gate, rec), tokens, ids, resolver)
	work.RegisterProjectRoutes(mux, module, handler.NewProjects(projects, rec), tokens, ids, resolver)

	type obj = map[string]any
	call := func(as, org, method, path string, body any, want int) obj {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/v1/work"+path, bytes.NewReader(raw))
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s %s in %s = %d, want %d: %s", as, method, path, org, rr.Code, want, rr.Body)
		}
		var env struct{ Data obj }
		must(json.Unmarshal(rr.Body.Bytes(), &env))
		return env.Data
	}
	const get, put, patch = http.MethodGet, http.MethodPut, http.MethodPatch
	settings := func(enabled, customer bool, providers ...string) {
		t.Helper()
		call("admin", "a", put, "/ai/settings", obj{"enabled": enabled, "customer_data": customer, "providers": append([]string{}, providers...)}, 200)
	}
	project := func(id uuid.UUID, body obj, want int) obj {
		t.Helper()
		return call("lead", "a", patch, "/projects/"+id.String(), body, want)
	}
	// expect asks both the endpoint and the gate; reason "" means open.
	expect := func(id uuid.UUID, rowID int64, content model.AIContent, reason string, want error) {
		t.Helper()
		if content == model.AIContentInternal {
			got := call("ali", "a", get, "/projects/"+id.String()+"/ai", nil, 200)
			if r, _ := got["reason"].(string); r != reason || got["available"] != (reason == "") {
				t.Fatalf("availability = %v, want %q", got, reason)
			}
		}
		before := engine.calls
		_, err := gate.Run(ctx, orgs["a"], users["ali"].ID, rowID, usecase.AICall{Task: "reply", Content: content, Input: "x"})
		if !errors.Is(err, want) || (want == nil && err != nil) {
			t.Fatalf("run = %v, want %v", err, want)
		}
		if sent := engine.calls - before; (want == nil) != (sent == 1) {
			t.Fatalf("%d calls reached the provider with %v", sent, want)
		}
	}
	const internal, customer = model.AIContentInternal, model.AIContentCustomer

	// Nobody approved a provider yet.
	got := call("ali", "a", get, "/ai/settings", nil, 200)
	if got["enabled"] != true || got["customer_data"] != false || len(got["providers"].([]any)) != 0 || got["can_manage"] != false {
		t.Fatalf("defaults = %v", got)
	}
	expect(normal, normalID, internal, "WORK_AI_PROVIDER_NOT_APPROVED", ai.ErrProviderNotApproved)

	// Only tenant.work.admin decides, also not a manager of the department.
	valid := obj{"enabled": true, "customer_data": false, "providers": []string{"anthropic"}}
	call("lead", "a", put, "/ai/settings", valid, 403)
	call("admin", "a", put, "/ai/settings", obj{"enabled": true, "customer_data": false, "providers": []string{"other"}}, 400)
	call("admin", "a", put, "/ai/settings", obj{"enabled": true, "providers": []string{}}, 400)
	settings(true, false, "openai")
	expect(normal, normalID, internal, "WORK_AI_PROVIDER_NOT_APPROVED", ai.ErrProviderNotApproved)
	settings(true, false, "openai", "anthropic")
	settings(true, false, "anthropic", "openai") // same settings: no event, no audit
	expect(normal, normalID, internal, "", nil)
	if o := engine.options; !o.ForceMask || !o.OmitContent || !slices.Equal(o.Providers, []string{"anthropic", "openai"}) {
		t.Fatalf("options = %+v", o)
	}

	// The organization's own policy comes first.
	engine.off = "AI_DISABLED"
	if got := call("ali", "a", get, "/projects/"+normal.String()+"/ai", nil, 200); got["reason"] != "AI_DISABLED" || got["available"] != false {
		t.Fatalf("availability = %v", got)
	}
	engine.off = ""

	// A private project is closed until its manager opens it.
	expect(secret, secretID, internal, "WORK_AI_PROJECT_DISABLED", model.ErrAIProjectDisabled)
	call("ali", "a", patch, "/projects/"+secret.String(), obj{"ai_enabled": true}, 403)
	call("outsider", "a", get, "/projects/"+secret.String()+"/ai", nil, 404)
	if p := project(secret, obj{"ai_enabled": true}, 200); p["ai_enabled"] != true || p["effective_ai_enabled"] != true {
		t.Fatalf("project = %v", p)
	}
	expect(secret, secretID, internal, "", nil)
	if p := project(secret, obj{"ai_enabled": nil}, 200); p["ai_enabled"] != nil || p["effective_ai_enabled"] != false {
		t.Fatalf("project = %v", p)
	}
	expect(secret, secretID, internal, "WORK_AI_PROJECT_DISABLED", model.ErrAIProjectDisabled)

	// Other projects are open and can be closed; another change keeps it so.
	project(normal, obj{"ai_enabled": false}, 200)
	project(normal, obj{"name": "Yeni ad"}, 200)
	expect(normal, normalID, internal, "WORK_AI_PROJECT_DISABLED", model.ErrAIProjectDisabled)

	// Becoming private forgets that the project was open, unless said again.
	project(normal, obj{"ai_enabled": true}, 200)
	if p := project(normal, obj{"privacy": "private"}, 200); p["ai_enabled"] != nil || p["effective_ai_enabled"] != false {
		t.Fatalf("private = %v", p)
	}
	expect(normal, normalID, internal, "WORK_AI_PROJECT_DISABLED", model.ErrAIProjectDisabled)
	project(normal, obj{"privacy": "restricted"}, 200)
	if p := project(normal, obj{"privacy": "private", "ai_enabled": true}, 200); p["effective_ai_enabled"] != true {
		t.Fatalf("private = %v", p)
	}
	project(normal, obj{"privacy": "restricted", "ai_enabled": nil}, 200)

	// A project that was closed stays closed when it opens up again.
	project(normal, obj{"ai_enabled": false}, 200)
	project(normal, obj{"privacy": "private"}, 200)
	if p := project(normal, obj{"privacy": "restricted"}, 200); p["ai_enabled"] != false || p["effective_ai_enabled"] != false {
		t.Fatalf("closed project = %v", p)
	}
	project(normal, obj{"ai_enabled": nil}, 200)

	// A project can also be opened to AI from the start; the log says so.
	made := call("lead", "a", http.MethodPost, "/projects", obj{"key": "NEW", "name": "Yeni", "privacy": "private", "ai_enabled": true, "owner_department_uuid": dept.Uuid}, 201)
	var logged bool
	must(pool.QueryRow(ctx, `SELECT COALESCE((payload->>'ai_enabled')::boolean, false) FROM work_audit_events WHERE resource_uuid = $1 AND action = 'work.projects.created'`, made["uuid"]).Scan(&logged))
	if made["effective_ai_enabled"] != true || !logged {
		t.Fatalf("created = %v, logged %v", made, logged)
	}

	// Text of customers needs its own consent, and its kind must be named.
	expect(normal, normalID, customer, "", model.ErrAICustomerData)
	settings(true, true, "anthropic")
	expect(normal, normalID, customer, "", nil)
	calls := engine.calls
	if _, err := gate.Run(ctx, orgs["a"], users["ali"].ID, normalID, usecase.AICall{Task: "reply", Input: "x"}); err == nil || engine.calls != calls {
		t.Fatalf("a call without its kind of content: %v", err)
	}

	// Off for the whole module.
	settings(false, true, "anthropic")
	expect(normal, normalID, internal, "WORK_AI_DISABLED", model.ErrAIDisabled)
	settings(true, true, "anthropic")

	// The other organization has its own settings and does not reach the project.
	if got := call("admin", "b", get, "/ai/settings", nil, 200); len(got["providers"].([]any)) != 0 || got["can_manage"] != true {
		t.Fatalf("settings of b = %v", got)
	}
	call("admin", "b", get, "/projects/"+normal.String()+"/ai", nil, 404)
	call("admin", "b", put, "/ai/settings", valid, 200)
	if _, err := gate.Run(ctx, orgs["b"], users["admin"].ID, normalID, usecase.AICall{Task: "reply", Content: internal, Input: "x"}); !errors.Is(err, model.ErrProjectNotFound) || engine.calls != calls {
		t.Fatalf("run across organizations: %v", err)
	}

	var eventCount, auditCount int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.config.updated'`, orgs["a"]).Scan(&eventCount))
	must(pool.QueryRow(ctx, `SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.config.updated' AND payload->>'kind' = 'ai'`, orgs["a"]).Scan(&auditCount))
	if eventCount != 5 || auditCount != 5 {
		t.Fatalf("%d events and %d audit rows for 5 changes", eventCount, auditCount)
	}
}
