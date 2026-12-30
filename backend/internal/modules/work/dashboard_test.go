package work_test

import (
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

// TestDashboard covers TMS-79 over HTTP: the trend, how SLA clocks ended, who
// sees whose workload, private projects and isolation.
func TestDashboard(t *testing.T) {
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// admin owns both organizations and manages the department, ali is a plain
	// member of the first.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "ali"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "dashboard-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Dashboard " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	if _, err := orgSvc.AddMember(ctx, orgUUIDs["a"], users["ali"].Uuid, "agent"); err != nil {
		t.Fatal(err)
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
	dev, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "dev", AiEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	admin, ali := users["admin"].ID, users["ali"].ID
	manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: dev.ID}, Relation: authz.Manager, Subject: authz.User(admin)}
	if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil); err != nil {
		t.Fatal(err)
	}

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	enabled := map[int64]bool{orgs["a"]: true, orgs["b"]: true}
	svc := usecase.New(stubEntitlements{enabled: enabled})
	resolver := configResolver{projectResolver{orgs: orgs, admin: admin}, orgUUIDs}
	projects := usecase.NewProjects(pool, q, az, az)
	tasks, reports := usecase.NewTasks(projects), usecase.NewReports(projects)
	work.RegisterReportRoutes(mux, svc, handler.NewReports(reports), tokens, ids, resolver)

	project := func(key, privacy string) model.ProjectDetail {
		t.Helper()
		p, err := projects.Create(ctx, orgs["a"], admin, model.ProjectInput{Key: &key, Name: &key, Privacy: &privacy, OwnerDepartmentUUID: &dev.Uuid})
		if err != nil {
			t.Fatal(err)
		}
		exec("UPDATE work_projects SET estimation_measure = $1 WHERE uuid = $2", model.MeasureStoryPoints, p.UUID)
		return p
	}
	// task makes a task in a category for an assignee (0: nobody), due some
	// days from today.
	task := func(p model.ProjectDetail, category string, assignee int64, due, points int) uuid.UUID {
		t.Helper()
		title := category
		out, err := tasks.Create(ctx, orgs["a"], admin, p.UUID, model.TaskInput{Title: &title})
		if err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE work_tasks t SET story_points = $1, assignee_user_id = NULLIF($2::bigint, 0),
			due_date = (now() AT TIME ZONE 'UTC')::date + $3::int, status_id = (
			SELECT i.id FROM work_config_items i WHERE i.organization_id = t.organization_id AND i.kind = 'status' AND i.category = $4
			ORDER BY i.sort_order LIMIT 1) WHERE t.uuid = $5`, points, assignee, due, category, out.UUID)
		return out.UUID
	}
	open, secret := project("OPN", "internal"), project("SEC", "private")
	task(open, model.CategoryTodo, ali, -1, 3)
	task(open, model.CategoryInProgress, ali, 5, 5)
	task(open, model.CategoryTodo, 0, 5, 1)
	task(open, model.CategoryDone, ali, -1, 8)
	deleted := task(open, model.CategoryTodo, ali, -1, 8)
	if _, err := tasks.Delete(ctx, orgs["a"], admin, deleted); err != nil {
		t.Fatal(err)
	}
	task(secret, model.CategoryTodo, admin, -1, 2)

	// request makes a request of a project with one clock: how many days ago
	// it was completed and breached; nil for neither.
	var contact int64
	if err := pool.QueryRow(ctx, "INSERT INTO contacts (organization_id, name) VALUES ($1, 'C') RETURNING id", orgs["a"]).Scan(&contact); err != nil {
		t.Fatal(err)
	}
	number := 0
	request := func(p model.ProjectDetail, metric string, completed, breached *int) int64 {
		t.Helper()
		number++
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO conversations (organization_id, number, contact_id, channel_type, source)
			VALUES ($1, $2, $3, 'email', 'inbound') RETURNING id`, orgs["a"], number, contact).Scan(&id); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO work_requests (organization_id, conversation_id, project_id)
			SELECT organization_id, $1, id FROM work_projects WHERE uuid = $2`, id, p.UUID)
		exec(`INSERT INTO conversation_sla_metrics (organization_id, conversation_id, metric, target_seconds, started_at, resumed_at, completed_at, breached_at)
			VALUES ($1, $2, $3, 3600, now(), now(), now() - make_interval(days => $4), now() - make_interval(days => $5))`,
			orgs["a"], id, metric, completed, breached)
		return id
	}
	day := func(n int) *int { return &n }
	request(open, "first_response", day(1), nil)    // met
	request(open, "first_response", day(2), nil)    // met
	request(open, "first_response", day(1), day(2)) // answered late
	request(open, "resolution", nil, day(1))        // breached, still open
	request(open, "resolution", day(40), nil)       // met before the window
	request(open, "resolution", nil, nil)           // still running
	request(open, "next_response", day(1), nil)     // not counted
	gone := request(open, "resolution", day(1), nil)
	exec("UPDATE conversations SET deleted_at = now() WHERE id = $1", gone)
	request(secret, "resolution", day(1), nil)

	if _, err := reports.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	// A day before, to see the trend hold more than today.
	exec(`INSERT INTO work_report_daily (organization_id, project_id, day, category, tasks, points, seconds)
		SELECT organization_id, id, (now() AT TIME ZONE 'UTC')::date - 1, 'todo', 7, 0, 0 FROM work_projects WHERE uuid = $1`, open.UUID)
	exec(`INSERT INTO work_report_daily (organization_id, project_id, day, category, tasks, points, seconds)
		SELECT organization_id, id, (now() AT TIME ZONE 'UTC')::date - 7, 'todo', 9, 0, 0 FROM work_projects WHERE uuid = $1`, open.UUID)

	get := func(as, org, path string, want int) (out model.Dashboard) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/work"+path, nil)
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s GET %s in %s = %d, want %d: %s", as, path, org, rr.Code, want, rr.Body)
		}
		if want == http.StatusOK {
			if err := json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{&out}); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	// load is open, in progress, overdue and points of each person; "" is the
	// unassigned work.
	load := func(d model.Dashboard) map[string][4]int64 {
		out := map[string][4]int64{}
		for _, r := range d.Workload {
			name := ""
			if r.User != nil {
				name = r.User.Name
			}
			out[name] = [4]int64{r.Open, r.InProgress, r.Overdue, r.Points}
		}
		return out
	}
	percent := func(v *int) int {
		if v == nil {
			return -1
		}
		return *v
	}
	sla := func(who string, got model.SLACompliance, met, breached int64, share int) {
		t.Helper()
		if got.Met != met || got.Breached != breached || percent(got.Percent) != share {
			t.Fatalf("%s = %d met, %d breached, %d%%; want %d, %d, %d%%", who, got.Met, got.Breached, percent(got.Percent), met, breached, share)
		}
	}
	departmentPath := "/departments/" + dev.Uuid.String() + "/dashboard"
	projectPath := "/projects/" + open.UUID.String() + "/dashboard"

	all := get("admin", "a", departmentPath, 200)
	if all.Days != 30 || all.WorkloadScope != model.WorkloadAll {
		t.Fatalf("admin = %+v", all)
	}
	want := map[string][4]int64{"ali": {2, 1, 1, 8}, "": {1, 0, 0, 1}, "admin": {1, 0, 1, 2}}
	if got := load(all); len(got) != 3 || got["ali"] != want["ali"] || got[""] != want[""] || got["admin"] != want["admin"] {
		t.Fatalf("admin workload = %v, want %v", got, want)
	}
	sla("first response", all.SLA.FirstResponse, 2, 1, 66)
	sla("resolution", all.SLA.Resolution, 1, 1, 50)

	// ali sees neither the private project nor other people.
	mine := get("ali", "a", departmentPath, 200)
	if got := load(mine); mine.WorkloadScope != model.WorkloadOwn || len(got) != 1 || got["ali"] != want["ali"] {
		t.Fatalf("ali workload = %s %v", mine.WorkloadScope, got)
	}
	sla("ali resolution", mine.SLA.Resolution, 0, 1, 0)
	get("ali", "a", "/projects/"+secret.UUID.String()+"/dashboard", 404)

	week := get("ali", "a", projectPath+"?days=7", 200)
	if len(week.Trend) != 2 || week.Trend[0].Open != 7 || week.Trend[0].Done != 0 || week.Trend[1].Open != 3 || week.Trend[1].Done != 1 {
		t.Fatalf("trend = %+v", week.Trend)
	}
	if month := get("admin", "a", projectPath, 200); len(month.Trend) != 3 {
		t.Fatalf("trend of 30 days = %+v", month.Trend)
	}
	sla("nothing ended", get("admin", "a", "/projects/"+project("NEW", "internal").UUID.String()+"/dashboard", 200).SLA.Resolution, 0, 0, -1)

	get("admin", "a", projectPath+"?days=12", 400)
	get("admin", "a", departmentPath+"?days=x", 400)
	// Another organization learns nothing, and neither does one with the module off.
	get("admin", "b", departmentPath, 404)
	get("admin", "b", projectPath, 404)
	enabled[orgs["a"]] = false
	get("admin", "a", departmentPath, 404)
}
