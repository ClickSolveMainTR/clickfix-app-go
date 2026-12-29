package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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

// TestSprints covers TMS-32 over HTTP: scope, one active sprint, closing and
// moving the unfinished tasks, burndown, access and isolation.
func TestSprints(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)
	suffix := uuid.NewString()[:8]
	// lead manages the project, eda edits it, ali only views it.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "eda", "ali"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "sprint-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Sprint " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "eda", "ali"} {
		if _, err := orgSvc.AddMember(ctx, orgUUIDs["a"], users[m].Uuid, "agent"); err != nil {
			t.Fatal(err)
		}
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
	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	dep, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: dep.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}
	if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil); err != nil {
		t.Fatal(err)
	}
	projects := usecase.NewProjects(pool, q, az, az)
	key, restricted := "SPR", "restricted"
	p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &restricted, OwnerDepartmentUUID: &dep.Uuid})
	if err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]string{"eda": authz.Editor, "ali": authz.Viewer} {
		if _, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, p.UUID, users[name].Uuid, model.MemberInput{Role: role}); err != nil {
			t.Fatal(err)
		}
	}

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: true, orgs["b"]: true}})
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	tasks := usecase.NewTasks(projects)
	work.RegisterProjectRoutes(mux, svc, handler.NewProjects(projects, nil), tokens, ids, resolver)
	work.RegisterConfigRoutes(mux, svc, handler.NewConfig(usecase.NewConfig(projects), nil), tokens, ids, resolver)
	work.RegisterTaskRoutes(mux, svc, handler.NewTasks(tasks, nil), tokens, ids, resolver)
	work.RegisterSprintRoutes(mux, svc, handler.NewSprints(usecase.NewSprints(tasks), nil), tokens, ids, resolver)

	type obj = map[string]any
	const get, post, patch, del, put = http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete, http.MethodPut
	call := func(as, org, method, path string, body any, want int, dst any) string {
		t.Helper()
		raw := []byte{}
		if body != nil {
			raw, _ = json.Marshal(body)
		}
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
			if err := json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}); err != nil {
				t.Fatal(err)
			}
		}
		return rr.Body.String()
	}
	create := func(title string) (out model.TaskDetail) {
		t.Helper()
		call("lead", "a", post, "/projects/"+p.UUID.String()+"/tasks", obj{"title": title}, 201, &out)
		return out
	}
	finished, open, cancelled := create("finished"), create("open"), create("cancelled")
	sprints := "/projects/" + p.UUID.String() + "/sprints"
	today := time.Now().UTC().Format(time.DateOnly)
	week := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	input := func(name string) obj { return obj{"name": name, "start_date": today, "end_date": week} }
	at := func(s model.Sprint, tail string) string { return "/sprints/" + s.UUID.String() + tail }
	scope := func(as string, task model.TaskDetail, s *model.Sprint, want int) {
		t.Helper()
		body := obj{"sprint_uuid": nil}
		if s != nil {
			body["sprint_uuid"] = s.UUID
		}
		call(as, "a", put, "/tasks/"+task.UUID.String()+"/sprint", body, want, nil)
	}

	var first, second model.Sprint
	call("eda", "a", post, sprints, input("no"), 403, nil)
	call("lead", "a", post, sprints, obj{"name": "x"}, 400, nil)
	call("lead", "a", post, sprints, obj{"name": "x", "start_date": week, "end_date": today}, 400, nil)
	call("lead", "a", post, sprints, input("Sprint 1"), 201, &first)
	call("lead", "a", post, sprints, input("Sprint 2"), 201, &second)

	scope("ali", open, &first, 403)
	scope("eda", finished, &first, 200)
	scope("eda", open, &first, 200)
	scope("eda", cancelled, &first, 200)

	call("lead", "a", post, at(first, "/close"), nil, 409, nil) // not started
	call("eda", "a", post, at(first, "/start"), nil, 403, nil)
	call("lead", "a", post, at(first, "/start"), nil, 200, &first)
	call("lead", "a", post, at(second, "/start"), nil, 409, nil)
	call("lead", "a", del, at(first, ""), nil, 409, nil)

	var config model.Config
	call("lead", "a", get, "/projects/"+p.UUID.String()+"/config", nil, 200, &config)
	status := map[string]uuid.UUID{}
	for _, it := range config.Statuses.Items {
		if it.Category != nil {
			status[*it.Category] = it.UUID
		}
	}
	for task, category := range map[*model.TaskDetail]string{&finished: model.CategoryDone, &cancelled: model.CategoryCancelled} {
		var cur model.TaskDetail
		call("lead", "a", get, "/tasks/"+task.UUID.String(), nil, 200, &cur)
		call("eda", "a", patch, "/tasks/"+task.UUID.String(), obj{"version": cur.Version, "status_uuid": status[category]}, 200, nil)
	}

	var detail model.SprintDetail
	call("ali", "a", get, at(first, ""), nil, 200, &detail)
	if detail.Sprint.Tasks != 2 || detail.Sprint.DoneTasks != 1 || len(detail.Tasks) != 3 {
		t.Fatalf("counts = %+v, %d tasks", detail.Sprint, len(detail.Tasks))
	}
	want := model.BurndownDay{Date: today, TotalTasks: 2, RemainingTasks: 1}
	if len(detail.Burndown) != 1 || detail.Burndown[0] != want {
		t.Fatalf("burndown = %+v", detail.Burndown)
	}

	var closed model.SprintCloseResult
	call("lead", "a", post, at(first, "/close"), nil, 200, &closed)
	if closed.Moved != 1 || closed.NextSprintUUID == nil || *closed.NextSprintUUID != second.UUID {
		t.Fatalf("close = %+v", closed)
	}
	call("lead", "a", get, at(second, ""), nil, 200, &detail)
	if len(detail.Tasks) != 1 || detail.Tasks[0].UUID != open.UUID {
		t.Fatalf("next sprint = %+v", detail.Tasks)
	}
	// Closing moved the task out, which the burndown of the closed one does not see.
	call("lead", "a", get, at(first, ""), nil, 200, &detail)
	if detail.Sprint.Status != model.SprintClosed || len(detail.Burndown) != 1 || detail.Burndown[0] != want {
		t.Fatalf("closed = %+v %+v", detail.Sprint, detail.Burndown)
	}
	scope("eda", open, &first, 400)
	call("lead", "a", patch, at(first, ""), obj{"name": "late"}, 409, nil)

	// The last sprint needs somewhere to put what is open.
	call("lead", "a", post, at(second, "/start"), nil, 200, nil)
	if body := call("lead", "a", post, at(second, "/close"), nil, 409, nil); !bytes.Contains([]byte(body), []byte("WORK_SPRINT_NO_NEXT")) {
		t.Fatalf("close without next = %s", body)
	}
	call("lead", "a", post, at(second, "/close"), obj{"to_backlog": true}, 200, &closed)
	if closed.Moved != 1 || closed.NextSprintUUID != nil {
		t.Fatalf("to backlog = %+v", closed)
	}

	var third model.Sprint
	call("lead", "a", post, sprints, input("Sprint 3"), 201, &third)
	scope("eda", open, &third, 200)
	call("lead", "a", del, at(third, ""), nil, 200, nil)
	var list model.SprintList
	call("ali", "a", get, sprints, nil, 200, &list)
	if len(list.Items) != 2 || list.CanManage || list.CanEdit {
		t.Fatalf("list = %+v", list)
	}

	// Another organization sees nothing.
	call("admin", "b", get, at(first, ""), nil, 404, nil)
	call("admin", "b", get, sprints, nil, 404, nil)
	call("admin", "b", post, at(first, "/start"), nil, 404, nil)
}
