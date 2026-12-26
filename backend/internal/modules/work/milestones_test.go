package work_test

import (
	"bytes"
	"context"
	"encoding/json"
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

// TestMilestones covers TMS-33 over HTTP: linking tasks, progress counted from
// them, access and isolation.
func TestMilestones(t *testing.T) {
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
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "milestone-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Milestone " + name + suffix, OwnerUserID: users["admin"].ID})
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
	key, restricted := "MLS", "restricted"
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
	work.RegisterMilestoneRoutes(mux, svc, handler.NewMilestones(usecase.NewMilestones(tasks), nil), tokens, ids, resolver)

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
	milestones := "/projects/" + p.UUID.String() + "/milestones"
	at := func(m model.Milestone) string { return "/milestones/" + m.UUID.String() }
	link := func(as string, task model.TaskDetail, m *model.Milestone, want int) {
		t.Helper()
		body := obj{"milestone_uuid": nil}
		if m != nil {
			body["milestone_uuid"] = m.UUID
		}
		call(as, "a", put, "/tasks/"+task.UUID.String()+"/milestone", body, want, nil)
	}

	var undated, dated model.Milestone
	call("eda", "a", post, milestones, obj{"name": "no"}, 403, nil)
	call("lead", "a", post, milestones, obj{}, 400, nil)
	call("lead", "a", post, milestones, obj{"name": " "}, 400, nil)
	call("lead", "a", post, milestones, obj{"name": strings.Repeat("ş", 121)}, 400, nil)
	call("lead", "a", post, milestones, obj{"name": "x", "due_date": "yarın"}, 400, nil)
	call("lead", "a", post, milestones, obj{"name": "Sonra"}, 201, &undated)
	call("lead", "a", post, milestones, obj{"name": "Sürüm 1", "due_date": "2027-01-15"}, 201, &dated)

	link("ali", open, &dated, 403)
	link("eda", finished, &dated, 200)
	link("eda", open, &dated, 200)
	link("eda", cancelled, &dated, 200)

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

	// The cancelled task is listed and does not count.
	var detail model.MilestoneDetail
	call("ali", "a", get, at(dated), nil, 200, &detail)
	if detail.Milestone.Tasks != 2 || detail.Milestone.DoneTasks != 1 || len(detail.Tasks) != 3 {
		t.Fatalf("progress = %+v, %d tasks", detail.Milestone, len(detail.Tasks))
	}

	var list model.MilestoneList
	call("ali", "a", get, milestones, nil, 200, &list)
	if len(list.Items) != 2 || list.Items[0].UUID != dated.UUID || list.CanManage || list.CanEdit {
		t.Fatalf("list = %+v", list)
	}

	// A task is in one milestone at a time.
	link("eda", open, &undated, 200)
	call("ali", "a", get, at(dated), nil, 200, &detail)
	if detail.Milestone.Tasks != 1 || detail.Milestone.DoneTasks != 1 {
		t.Fatalf("after moving = %+v", detail.Milestone)
	}
	link("eda", open, nil, 200)
	call("ali", "a", get, at(undated), nil, 200, &detail)
	if detail.Milestone.Tasks != 0 || len(detail.Tasks) != 0 {
		t.Fatalf("after unlinking = %+v", detail)
	}

	call("eda", "a", patch, at(dated), obj{"name": "x"}, 403, nil)
	call("lead", "a", patch, at(dated), obj{"due_date": ""}, 200, &dated)
	if dated.DueDate != nil || dated.Name != "Sürüm 1" {
		t.Fatalf("update = %+v", dated)
	}

	// Another organization sees nothing.
	call("admin", "b", get, at(dated), nil, 404, nil)
	call("admin", "b", get, milestones, nil, 404, nil)
	call("admin", "b", del, at(dated), nil, 404, nil)

	// Deleting keeps the tasks.
	call("eda", "a", del, at(dated), nil, 403, nil)
	call("lead", "a", del, at(dated), nil, 200, nil)
	call("lead", "a", get, at(dated), nil, 404, nil)
	call("lead", "a", get, "/tasks/"+finished.UUID.String(), nil, 200, nil)
}
