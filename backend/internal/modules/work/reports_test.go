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

// TestReports covers TMS-78 over HTTP: the totals of a department by status
// category, points and time side by side, what does not count, private
// projects, the refresh and isolation.
func TestReports(t *testing.T) {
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
	// admin owns both organizations, ali is a plain member of the first.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "ali"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "report-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Report " + name + suffix, OwnerUserID: users["admin"].ID})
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
	departments := map[string]db.Department{}
	for _, name := range []string{"dev", "ops"} {
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: name, AiEnabled: true})
		if err != nil {
			t.Fatal(err)
		}
		departments[name] = d
		manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: d.ID}, Relation: authz.Manager, Subject: authz.User(users["admin"].ID)}
		if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil); err != nil {
			t.Fatal(err)
		}
	}

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	enabled := map[int64]bool{orgs["a"]: true, orgs["b"]: true}
	svc := usecase.New(stubEntitlements{enabled: enabled})
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	projects := usecase.NewProjects(pool, q, az, az)
	tasks, times, reports := usecase.NewTasks(projects), usecase.NewTime(usecase.NewTasks(projects)), usecase.NewReports(projects)
	work.RegisterReportRoutes(mux, svc, handler.NewReports(reports), tokens, ids, resolver)

	admin := users["admin"].ID
	// project makes a project of a department with the given measure.
	project := func(key, department, privacy, measure string) model.ProjectDetail {
		t.Helper()
		dep := departments[department].Uuid
		p, err := projects.Create(ctx, orgs["a"], admin, model.ProjectInput{Key: &key, Name: &key, Privacy: &privacy, OwnerDepartmentUUID: &dep})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "UPDATE work_projects SET estimation_measure = $1 WHERE uuid = $2", measure, p.UUID); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// task makes a task and puts it in a category with points.
	task := func(p model.ProjectDetail, category string, points int) uuid.UUID {
		t.Helper()
		title := category
		out, err := tasks.Create(ctx, orgs["a"], admin, p.UUID, model.TaskInput{Title: &title})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE work_tasks t SET story_points = $1, status_id = (
			SELECT i.id FROM work_config_items i WHERE i.organization_id = t.organization_id AND i.kind = 'status' AND i.category = $2
			ORDER BY i.sort_order LIMIT 1) WHERE t.uuid = $3`, points, category, out.UUID); err != nil {
			t.Fatal(err)
		}
		return out.UUID
	}
	// Entries of one person may not overlap, so each hour is further back.
	hours := 0
	logHour := func(id uuid.UUID) {
		t.Helper()
		hours += 2
		start := time.Now().UTC().Add(-time.Duration(hours) * time.Hour)
		end := start.Add(time.Hour)
		if _, err := times.Add(ctx, orgs["a"], admin, id, model.TimeInput{StartedAt: &start, EndedAt: &end}); err != nil {
			t.Fatal(err)
		}
	}

	points := project("PTS", "dev", "internal", model.MeasureStoryPoints)
	timed := project("TIM", "dev", "internal", model.MeasureTimeTracking)
	secret := project("SEC", "dev", "private", model.MeasureStoryPoints)
	archived := project("ARC", "dev", "internal", model.MeasureStoryPoints)
	other := project("OTH", "ops", "internal", model.MeasureStoryPoints)
	// dev only contributes to the project of ops.
	if _, err := pool.Exec(ctx, `INSERT INTO work_project_departments (organization_id, project_id, department_id)
		SELECT organization_id, id, $1 FROM work_projects WHERE uuid = $2`, departments["dev"].ID, other.UUID); err != nil {
		t.Fatal(err)
	}

	todo := task(points, model.CategoryTodo, 3)
	task(points, model.CategoryDone, 5)
	// Time in a project that counts points is not turned into anything.
	logHour(task(points, model.CategoryDone, 0))
	deleted := task(points, model.CategoryTodo, 8)
	if _, err := tasks.Delete(ctx, orgs["a"], admin, deleted); err != nil {
		t.Fatal(err)
	}
	// And the points of a task in a project that counts time are not.
	running := task(timed, model.CategoryInProgress, 13)
	logHour(running)
	if _, err := times.Start(ctx, orgs["a"], admin, running, model.TimerInput{}); err != nil {
		t.Fatal(err)
	}
	task(secret, model.CategoryTodo, 2)
	task(archived, model.CategoryTodo, 21)
	if _, err := pool.Exec(ctx, "UPDATE work_projects SET archived_at = now() WHERE uuid = $1", archived.UUID); err != nil {
		t.Fatal(err)
	}
	task(other, model.CategoryTodo, 34)

	get := func(as, org, path string, want int, dst any) {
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
		if dst != nil {
			if err := json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}); err != nil {
				t.Fatal(err)
			}
		}
	}
	department := func(as string) (out model.DepartmentReport) {
		t.Helper()
		get(as, "a", "/departments/"+departments["dev"].Uuid.String()+"/report", 200, &out)
		return out
	}
	ofProject := func(p model.ProjectDetail) (out model.ProjectReport) {
		t.Helper()
		get("admin", "a", "/projects/"+p.UUID.String()+"/report", 200, &out)
		return out
	}
	refresh := func() {
		t.Helper()
		if _, err := reports.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
	}
	number := func(v *int64) int64 {
		if v == nil {
			return -1
		}
		return *v
	}
	// want is tasks, points and seconds per category, in the order of the workflow.
	type row struct{ tasks, points, seconds int64 }
	check := func(who string, got model.ReportTotals, want ...row) {
		t.Helper()
		categories := []string{model.CategoryTodo, model.CategoryInProgress, model.CategoryInReview, model.CategoryDone, model.CategoryCancelled}
		if len(got.Categories) != len(categories) {
			t.Fatalf("%s categories = %+v", who, got.Categories)
		}
		total := row{}
		for i, c := range got.Categories {
			have := row{c.Tasks, number(c.Points), number(c.Seconds)}
			if c.Category != categories[i] || have != want[i] {
				t.Fatalf("%s %s = %+v, want %+v", who, c.Category, have, want[i])
			}
			total = row{total.tasks + want[i].tasks, total.points + want[i].points, total.seconds + want[i].seconds}
		}
		// -1 stands for null, which does not add up.
		if want[0].points < 0 {
			total.points = -1
		}
		if want[0].seconds < 0 {
			total.seconds = -1
		}
		if have := (row{got.Tasks, number(got.Points), number(got.Seconds)}); have != total {
			t.Fatalf("%s total = %+v, want %+v", who, have, total)
		}
	}

	// Before the first refresh nothing is counted yet.
	if r := ofProject(points); r.RefreshedAt != nil || r.Tasks != 0 {
		t.Fatalf("before refresh = %+v", r)
	}
	refresh()
	refresh() // twice gives the same numbers

	all := department("admin")
	check("admin", all.ReportTotals, row{2, 5, 0}, row{1, 0, 3600}, row{0, 0, 0}, row{2, 5, 0}, row{0, 0, 0})
	if len(all.Projects) != 3 || all.RefreshedAt == nil {
		t.Fatalf("admin projects = %+v", all.Projects)
	}
	// ali does not see the private project.
	mine := department("ali")
	check("ali", mine.ReportTotals, row{1, 3, 0}, row{1, 0, 3600}, row{0, 0, 0}, row{2, 5, 0}, row{0, 0, 0})
	if len(mine.Projects) != 2 {
		t.Fatalf("ali projects = %+v", mine.Projects)
	}
	get("ali", "a", "/projects/"+secret.UUID.String()+"/report", 404, nil)

	// A project that counts time has no points, and the other way round.
	if r := ofProject(timed); r.Points != nil || number(r.Seconds) != 3600 || r.Measure != model.MeasureTimeTracking {
		t.Fatalf("timed = %+v", r)
	}
	if r := ofProject(points); r.Seconds != nil || number(r.Points) != 8 {
		t.Fatalf("points = %+v", r)
	}

	// A category that empties goes back to zero.
	if _, err := pool.Exec(ctx, `UPDATE work_tasks t SET status_id = (
		SELECT i.id FROM work_config_items i WHERE i.organization_id = t.organization_id AND i.kind = 'status' AND i.category = 'done'
		ORDER BY i.sort_order LIMIT 1) WHERE t.uuid = $1`, todo); err != nil {
		t.Fatal(err)
	}
	refresh()
	check("moved", ofProject(points).ReportTotals, row{0, 0, -1}, row{0, 0, -1}, row{0, 0, -1}, row{3, 8, -1}, row{0, 0, -1})

	// Another organization learns nothing, and neither does one with the module off.
	get("admin", "b", "/departments/"+departments["dev"].Uuid.String()+"/report", 404, nil)
	get("admin", "b", "/projects/"+points.UUID.String()+"/report", 404, nil)
	enabled[orgs["a"]] = false
	get("admin", "a", "/departments/"+departments["dev"].Uuid.String()+"/report", 404, nil)
}
