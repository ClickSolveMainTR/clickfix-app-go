package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestEstimateSuggestion covers TMS-75: which finished tasks count, the kind
// by measure, who may ask, isolation and the AI rules.
func TestEstimateSuggestion(t *testing.T) {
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
	// lead manages the projects, ali edits, vera views, outsider sees none.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "ali", "vera", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "est-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "E", Status: "active"})
		must(err)
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Est " + name + suffix, OwnerUserID: users["admin"].ID})
		must(err)
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "ali", "vera", "outsider"} {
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
	dept, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	must(err)
	az, err := authz.New(pool, q, nil, "test")
	must(err)
	must(az.Write(ctx, q, orgs["a"], []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: dept.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}}, nil))
	projects := usecase.NewProjects(pool, q, az, az)
	open := func(key string) uuid.UUID {
		t.Helper()
		privacy := "restricted"
		p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &privacy, OwnerDepartmentUUID: &dept.Uuid})
		must(err)
		for name, role := range map[string]string{"ali": authz.Editor, "vera": authz.Viewer} {
			_, _, err = projects.SetMember(ctx, orgs["a"], users["lead"].ID, p.UUID, users[name].Uuid, model.MemberInput{Role: role})
			must(err)
		}
		return p.UUID
	}
	main, second := open("EST"), open("OTH")

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	engine := &fakeEngine{}
	mux := http.NewServeMux()
	module := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: true, orgs["b"]: true}})
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	work.RegisterAIRoutes(mux, module, handler.NewAI(usecase.NewAI(projects, engine), nil), tokens, ids, resolver)
	work.RegisterProjectRoutes(mux, module, handler.NewProjects(projects, nil), tokens, ids, resolver)
	work.RegisterConfigRoutes(mux, module, handler.NewConfig(usecase.NewConfig(projects), nil), tokens, ids, resolver)
	work.RegisterTaskRoutes(mux, module, handler.NewTasks(usecase.NewTasks(projects), nil), tokens, ids, resolver)

	type obj = map[string]any
	call := func(as, org, method, path string, body any, want int, dst any) string {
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
		if dst != nil {
			must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}))
		}
		return rr.Body.String()
	}
	const get, post, put, patch, del = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete
	path := func(p uuid.UUID) string { return "/projects/" + p.String() }
	var config model.Config
	call("lead", "a", get, path(main)+"/config", nil, 200, &config)
	status := map[string]uuid.UUID{}
	for _, it := range config.Statuses.Items {
		status[*it.Category] = it.UUID
	}
	// add creates a task and, with minutes, records time on it.
	add := func(p uuid.UUID, title, category string, points any, minutes int) model.TaskDetail {
		t.Helper()
		var out model.TaskDetail
		call("lead", "a", post, path(p)+"/tasks", obj{"title": title, "status_uuid": status[category], "story_points": points}, 201, &out)
		if minutes > 0 {
			_, err := pool.Exec(ctx, `INSERT INTO work_time_entries (organization_id, project_id, task_id, user_id, started_at, ended_at, manual)
				SELECT organization_id, project_id, id, $2, now() - make_interval(mins => $3), now(), true FROM work_tasks WHERE uuid = $1`, out.UUID, users["ali"].ID, minutes)
			must(err)
		}
		return out
	}
	number := func(task model.TaskDetail) string { return strings.Split(task.Code, "-")[1] }
	ask := func(p uuid.UUID) (out model.EstimateSuggestion) {
		t.Helper()
		call("ali", "a", post, path(p)+"/estimate-suggestion", obj{"title": "Yeni ekran", "description": "Form"}, 200, &out)
		return out
	}
	refused := func(as, org string, p uuid.UUID, body obj, want int, code string) {
		t.Helper()
		before := engine.calls
		if got := call(as, org, post, path(p)+"/estimate-suggestion", body, want, nil); !strings.Contains(got, code) || engine.calls != before {
			t.Fatalf("%d calls, want %s: %s", engine.calls-before, code, got)
		}
	}
	task := obj{"title": "Yeni ekran"}

	five := add(main, "beş", "done", 5, 60)
	eight := add(main, "sekiz", "done", 8, 0)
	// None of these is history.
	add(main, "açık", "todo", 3, 30)
	add(main, "iptal", "cancelled", 3, 30)
	add(main, "değersiz", "done", nil, 0)
	gone := add(main, "silinen", "done", 3, 30)
	call("lead", "a", del, "/tasks/"+gone.UUID.String(), nil, 200, nil)
	add(second, "başka proje", "done", 3, 30)

	call("lead", "a", patch, path(main), obj{"estimation_measure": "story_points"}, 200, nil)
	if got := ask(main); got.Kind != "story_points" || got.Reason == nil || *got.Reason != "not_enough_history" || got.StoryPoints != nil || engine.calls != 0 {
		t.Fatalf("2 tasks = %+v after %d calls", got, engine.calls)
	}
	two := add(main, "iki", "done", 2, 120)

	// Nobody approved a provider yet.
	refused("ali", "a", main, task, 403, "WORK_AI_PROVIDER_NOT_APPROVED")
	call("admin", "a", put, "/ai/settings", obj{"enabled": true, "customer_data": false, "providers": []string{"anthropic"}}, 200, nil)

	// The median of what the model picked; made up numbers do not count.
	engine.text = fmt.Sprintf(`{"similar":[%s,999,%s,%s]}`, number(eight), number(two), number(five))
	got := ask(main)
	if got.StoryPoints == nil || *got.StoryPoints != 5 || got.Seconds != nil || got.Reason != nil || len(got.Similar) != 3 ||
		got.Similar[0].Code != eight.Code || got.Similar[0].Seconds != nil || *got.Similar[1].Seconds != 7200 {
		t.Fatalf("points = %+v", got)
	}
	for _, other := range []string{"açık", "iptal", "değersiz", "silinen", "başka proje"} {
		if strings.Contains(engine.input.Input, other) {
			t.Errorf("%q was sent", other)
		}
	}
	if engine.input.Task != "reply" || !engine.options.ForceMask || !engine.options.OmitContent || !strings.Contains(engine.input.Input, "Yeni ekran") {
		t.Fatalf("call = %+v", engine.input)
	}
	engine.text = `{"similar":[]}`
	if got = ask(main); got.Reason == nil || *got.Reason != "no_similar" || got.StoryPoints != nil {
		t.Fatalf("nothing similar = %+v", got)
	}
	engine.text = "not json"
	call("ali", "a", post, path(main)+"/estimate-suggestion", task, 503, nil)

	// Every other project gets the time worked.
	call("lead", "a", patch, path(main), obj{"estimation_measure": "none"}, 200, nil)
	add(main, "süreli", "done", nil, 180)
	engine.text = fmt.Sprintf(`{"similar":[%s,%s]}`, number(five), number(two))
	for _, measure := range []string{"none", "time_tracking"} {
		call("lead", "a", patch, path(main), obj{"estimation_measure": measure}, 200, nil)
		if got = ask(main); got.Kind != "time" || got.Seconds == nil || *got.Seconds != 7200 || got.StoryPoints != nil {
			t.Fatalf("%s = %+v", measure, got)
		}
		if strings.Contains(engine.input.Input, "sekiz") {
			t.Fatal("a task without time was sent")
		}
	}

	// Who may ask, and for what.
	refused("vera", "a", main, task, 403, "")
	refused("outsider", "a", main, task, 404, "")
	refused("admin", "b", main, task, 404, "")
	refused("ali", "a", main, obj{"title": "  "}, 400, "title")
	refused("ali", "a", main, obj{"title": "x", "description": strings.Repeat("x", 50001)}, 400, "description")

	// The AI rules of the project, and an archived one.
	call("lead", "a", patch, path(main), obj{"privacy": "private"}, 200, nil)
	refused("ali", "a", main, task, 403, "WORK_AI_PROJECT_DISABLED")
	_, err = pool.Exec(ctx, "UPDATE work_projects SET archived_at = now() WHERE uuid = $1", second)
	must(err)
	refused("ali", "a", second, task, 409, "PROJECT_ARCHIVED")
}
