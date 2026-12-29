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

// TestGoals covers TMS-34 over HTTP: the tree, progress from tasks, milestones
// and goals below, access and isolation.
func TestGoals(t *testing.T) {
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
	for _, name := range []string{"admin", "lead", "eda", "ali", "out"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "goals-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Goals " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "eda", "ali", "out"} {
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
	key, restricted := "GOL", "restricted"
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
	work.RegisterMilestoneRoutes(mux, svc, handler.NewMilestones(usecase.NewMilestones(tasks), nil), tokens, ids, resolver)
	work.RegisterGoalRoutes(mux, svc, handler.NewGoals(usecase.NewGoals(tasks)), tokens, ids, resolver)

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
	goal := func(as string, body obj, want int) (out model.Goal) {
		t.Helper()
		call(as, "a", post, "/goals", body, want, &out)
		return out
	}
	top := goal("admin", obj{"name": "Company", "scope": "organization"}, 201)
	sub := goal("lead", obj{"name": "Project", "scope": "project", "project_uuid": p.UUID, "parent_uuid": top.UUID}, 201)
	// Whoever does not manage the scope sets up nothing there, and a goal is
	// never wider than the goal above it.
	goal("ali", obj{"name": "x", "scope": "organization"}, 403)
	goal("ali", obj{"name": "x", "scope": "project", "project_uuid": p.UUID}, 403)
	goal("admin", obj{"name": "x", "scope": "organization", "parent_uuid": sub.UUID}, 400)
	goal("admin", obj{"name": " ", "scope": "organization"}, 400)

	// lead manages the department: its goals and those of its projects may
	// stand below, an organization goal may not.
	area := goal("lead", obj{"name": "Area", "scope": "department", "department_uuid": dep.Uuid}, 201)
	goal("ali", obj{"name": "x", "scope": "department", "department_uuid": dep.Uuid}, 403)
	goal("lead", obj{"name": "Below", "scope": "project", "project_uuid": p.UUID, "parent_uuid": area.UUID}, 201)
	goal("admin", obj{"name": "x", "scope": "organization", "parent_uuid": area.UUID}, 400)
	call("lead", "a", http.MethodDelete, "/goals/"+area.UUID.String(), nil, 200, nil)
	done, open := create("done"), create("open")
	var cfg model.Config
	call("lead", "a", get, "/projects/"+p.UUID.String()+"/config", nil, 200, &cfg)
	var doneStatus uuid.UUID
	for _, item := range cfg.Statuses.Items {
		if item.Category != nil && *item.Category == "done" {
			doneStatus = item.UUID
		}
	}
	call("lead", "a", http.MethodPatch, "/tasks/"+done.UUID.String(), obj{"version": done.Version, "status_uuid": doneStatus}, 200, nil)
	path := "/goals/" + sub.UUID.String()
	call("lead", "a", put, path+"/tasks/"+done.UUID.String(), nil, 200, nil)
	call("lead", "a", put, path+"/tasks/"+done.UUID.String(), nil, 200, nil)
	call("lead", "a", put, path+"/tasks/"+open.UUID.String(), nil, 200, nil)
	call("ali", "a", put, path+"/tasks/"+open.UUID.String(), nil, 403, nil)

	progress := func(as, id string) (int, model.GoalDetail) {
		t.Helper()
		var d model.GoalDetail
		call(as, "a", get, "/goals/"+id, nil, 200, &d)
		return d.Goal.Progress, d
	}
	if n, d := progress("ali", sub.UUID.String()); n != 50 || len(d.Tasks) != 2 {
		t.Fatalf("project goal = %d %+v", n, d)
	}
	// The goal below counts in the one above, also for who does not see it.
	if n, _ := progress("ali", top.UUID.String()); n != 50 {
		t.Fatalf("top = %d", n)
	}
	var milestone model.Milestone
	call("lead", "a", post, "/projects/"+p.UUID.String()+"/milestones", obj{"name": "M"}, 201, &milestone)
	call("lead", "a", put, "/tasks/"+done.UUID.String()+"/milestone", obj{"milestone_uuid": milestone.UUID}, 200, nil)
	call("out", "a", put, path+"/milestones/"+milestone.UUID.String(), nil, 404, nil)
	call("lead", "a", put, path+"/milestones/"+milestone.UUID.String(), nil, 200, nil)
	if n, _ := progress("lead", top.UUID.String()); n != 66 {
		t.Fatalf("top with milestone = %d", n)
	}

	// The project is restricted: an outsider sees neither its goal nor its items.
	var list model.GoalList
	call("out", "a", get, "/goals", nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].UUID != top.UUID || list.Items[0].Progress != 66 || list.CanCreateOrganization {
		t.Fatalf("outsider list = %+v", list)
	}
	call("out", "a", get, path, nil, 404, nil)
	call("out", "a", http.MethodDelete, "/goals/"+top.UUID.String(), nil, 403, nil)

	// Another organization.
	call("admin", "b", get, "/goals", nil, 200, &list)
	if len(list.Items) != 0 {
		t.Fatalf("other organization = %+v", list.Items)
	}
	call("admin", "b", get, path, nil, 404, nil)
	call("admin", "b", post, "/goals", obj{"name": "x", "scope": "organization", "parent_uuid": top.UUID}, 400, nil)

	call("lead", "a", http.MethodPatch, path, obj{"name": "Renamed", "due_date": "2027-06-30"}, 200, nil)
	call("lead", "a", http.MethodDelete, path+"/tasks/"+open.UUID.String(), nil, 200, nil)
	if n, _ := progress("lead", sub.UUID.String()); n != 100 {
		t.Fatalf("after unlink = %d", n)
	}
	call("lead", "a", http.MethodDelete, path, nil, 200, nil)
	call("admin", "a", http.MethodDelete, "/goals/"+top.UUID.String(), nil, 200, nil)
}
