package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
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

// TestCalendar covers TMS-35 over HTTP: dated things of the visible projects,
// the range, access and isolation.
func TestCalendar(t *testing.T) {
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
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "calendar-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Calendar " + name + suffix, OwnerUserID: users["admin"].ID})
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
	key, restricted := "CAL", "restricted"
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
	work.RegisterCalendarRoutes(mux, svc, handler.NewCalendar(usecase.NewCalendar(projects)), tokens, ids, resolver)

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
	create := func(title, due string) (out model.TaskDetail) {
		t.Helper()
		body := obj{"title": title}
		if due != "" {
			body["due_date"] = due
		}
		call("lead", "a", post, "/projects/"+p.UUID.String()+"/tasks", body, 201, &out)
		return out
	}
	create("in range", "2027-03-10")
	create("next month", "2027-04-02")
	create("no date", "")
	base := "/projects/" + p.UUID.String()
	call("lead", "a", post, base+"/sprints", obj{"name": "S", "start_date": "2027-02-20", "end_date": "2027-03-01"}, 201, nil)
	call("lead", "a", post, base+"/milestones", obj{"name": "M", "due_date": "2027-03-31"}, 201, nil)

	const march = "/calendar?from=2027-03-01&to=2027-04-01"
	kinds := func(as, path string) map[string]string {
		var cal model.Calendar
		call(as, "a", get, path, nil, 200, &cal)
		out := map[string]string{}
		for _, it := range cal.Items {
			out[it.Kind] += it.Title + ";"
		}
		return out
	}
	want := map[string]string{"task": "in range;", "sprint": "S;", "milestone": "M;"}
	for _, path := range []string{march, march + "&project_uuid=" + p.UUID.String()} {
		if got := kinds("ali", path); !maps.Equal(got, want) {
			t.Fatalf("%s = %v", path, got)
		}
	}
	// A member of the organization who is not in the restricted project.
	if got := kinds("out", march); len(got) != 0 {
		t.Fatalf("outsider sees %v", got)
	}
	call("out", "a", get, march+"&project_uuid="+p.UUID.String(), nil, 404, nil)

	call("ali", "a", get, "/calendar?from=2027-03-01", nil, 400, nil)
	call("ali", "a", get, "/calendar?from=2027-03-01&to=2027-03-01", nil, 400, nil)
	call("ali", "a", get, "/calendar?from=2027-01-01&to=2027-12-31", nil, 400, nil)
	call("ali", "a", get, march+"&project_uuid=x", nil, 400, nil)

	// Another organization sees nothing.
	var other model.Calendar
	call("admin", "b", get, march, nil, 200, &other)
	if len(other.Items) != 0 {
		t.Fatalf("other organization = %+v", other.Items)
	}
	call("admin", "b", get, march+"&project_uuid="+p.UUID.String(), nil, 404, nil)
}
