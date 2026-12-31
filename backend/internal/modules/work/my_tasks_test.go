package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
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
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestMyTasks covers GET /v1/work/my-tasks (CF-289): only the caller's tasks,
// open ones by default, nearest due date first, the filters, a private
// project the caller does not see, archived projects, the module switch and
// organization isolation.
func TestMyTasks(t *testing.T) {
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	suffix := uuid.NewString()[:8]
	// lead manages the department; ali views MOB and OLD; outsider only uses
	// the module.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "ali", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "mytasks-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		must(err)
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b", "off"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "My tasks " + name + suffix, OwnerUserID: users["admin"].ID})
		must(err)
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "ali", "outsider"} {
		_, err := orgSvc.AddMember(ctx, orgUUIDs["a"], users[m].Uuid, "agent")
		must(err)
	}
	orgIDs := []int64{orgs["a"], orgs["b"], orgs["off"]}
	t.Cleanup(func() {
		for _, stmt := range []string{"DELETE FROM outbox_events WHERE organization_id = ANY($1)", "DELETE FROM activity_events WHERE organization_id = ANY($1)", "DELETE FROM organizations WHERE id = ANY($1)"} {
			if _, err := pool.Exec(ctx, stmt, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	az, err := authz.New(pool, q, nil, "test")
	must(err)
	d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	must(err)
	manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: d.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}
	must(az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil))
	projects := usecase.NewProjects(pool, q, az, az)
	tasks := usecase.NewTasks(projects)
	project := func(key, privacy string) model.ProjectDetail {
		t.Helper()
		p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &privacy, OwnerDepartmentUUID: &d.Uuid})
		must(err)
		return p
	}
	mob, sec, old := project("MOB", "restricted"), project("SEC", "private"), project("OLD", "restricted")
	for _, p := range []model.ProjectDetail{mob, old} {
		_, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, p.UUID, users["ali"].Uuid, model.MemberInput{Role: authz.Viewer})
		must(err)
	}

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: true, orgs["b"]: true}})
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	work.RegisterTaskRoutes(mux, svc, handler.NewTasks(tasks, activity.NewRecorder(q, nil)), tokens, ids, resolver)

	type obj = map[string]any
	call := func(as, org, method, path string, body any, want int, dst any) {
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
			must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}))
		}
	}
	config, err := usecase.NewConfig(projects).Project(ctx, orgs["a"], users["lead"].ID, mob.UUID)
	must(err)
	status := func(name string) uuid.UUID {
		t.Helper()
		i := slices.IndexFunc(config.Statuses.Items, func(it model.ConfigItem) bool { return it.Name == name })
		if i < 0 {
			t.Fatalf("no status %q", name)
		}
		return config.Statuses.Items[i].UUID
	}
	create := func(p model.ProjectDetail, body obj) (out model.TaskDetail) {
		t.Helper()
		call("lead", "a", http.MethodPost, "/projects/"+p.UUID.String()+"/tasks", body, 201, &out)
		return out
	}
	ali := users["ali"].Uuid
	create(mob, obj{"title": "geç", "assignee_uuid": ali, "due_date": "2026-12-30"})                                          // MOB-1
	create(mob, obj{"title": "erken", "assignee_uuid": ali, "due_date": "2026-12-26", "status_uuid": status("Devam ediyor")}) // MOB-2
	create(mob, obj{"title": "tarihsiz", "assignee_uuid": ali})                                                               // MOB-3
	create(mob, obj{"title": "bitti", "assignee_uuid": ali, "status_uuid": status("Bitti")})                                  // MOB-4
	create(mob, obj{"title": "başkası", "assignee_uuid": users["lead"].Uuid})                                                 // MOB-5
	create(mob, obj{"title": "atanmamış"})                                                                                    // MOB-6
	create(old, obj{"title": "arşiv", "assignee_uuid": ali})                                                                  // OLD-1
	// ali does not see SEC; an assignment left behind must not show it.
	secret := create(sec, obj{"title": "gizli"})
	_, err = pool.Exec(ctx, "UPDATE work_tasks SET assignee_user_id = $1 WHERE uuid = $2", users["ali"].ID, secret.UUID)
	must(err)
	_, err = pool.Exec(ctx, "UPDATE work_projects SET archived_at = now() WHERE uuid = $1", old.UUID)
	must(err)

	list := func(as, org, query string) string {
		t.Helper()
		var page struct {
			Items []model.DispatchedTask
			Total int
		}
		call(as, org, http.MethodGet, "/my-tasks?"+query, nil, 200, &page)
		codes := []string{}
		for _, it := range page.Items {
			if it.Assignee == nil || it.Assignee.UUID != users[as].Uuid {
				t.Fatalf("%s got %s assigned to %+v", as, it.Code, it.Assignee)
			}
			if !strings.HasPrefix(it.Code, it.Project.Key+"-") {
				t.Fatalf("%s has project %+v", it.Code, it.Project)
			}
			codes = append(codes, it.Code)
		}
		if page.Total != len(codes) {
			t.Fatalf("%s: total %d of %v", query, page.Total, codes)
		}
		return strings.Join(codes, " ")
	}
	for query, want := range map[string]string{
		"":                                  "MOB-2 MOB-1 MOB-3",
		"category=done":                     "MOB-4",
		"category=todo,done":                "MOB-1 MOB-3 MOB-4",
		"category=cancelled":                "",
		"project_uuid=" + mob.UUID.String(): "MOB-2 MOB-1 MOB-3",
		"project_uuid=" + sec.UUID.String(): "",
		"project_uuid=" + old.UUID.String(): "",
	} {
		if got := list("ali", "a", query); got != want {
			t.Errorf("ali %q = %q, want %q", query, got, want)
		}
	}
	if got := list("lead", "a", ""); got != "MOB-5" {
		t.Errorf("lead = %q", got)
	}
	if got := list("outsider", "a", ""); got != "" {
		t.Errorf("outsider = %q", got)
	}
	// Paging keeps the order and the total.
	var page struct {
		Items []model.DispatchedTask
		Total int
	}
	call("ali", "a", http.MethodGet, "/my-tasks?limit=1&offset=1", nil, 200, &page)
	if page.Total != 3 || len(page.Items) != 1 || page.Items[0].Code != "MOB-1" {
		t.Fatalf("page = %+v", page)
	}
	for _, bad := range []string{"category=x", "category=open", "project_uuid=x", "sort=due_date"} {
		call("ali", "a", http.MethodGet, "/my-tasks?"+bad, nil, 400, nil)
	}
	// Another organization shows none of them; one with the module off is not found.
	if got := list("ali", "b", ""); got != "" {
		t.Errorf("ali in b = %q", got)
	}
	call("ali", "off", http.MethodGet, "/my-tasks", nil, 404, nil)
}
