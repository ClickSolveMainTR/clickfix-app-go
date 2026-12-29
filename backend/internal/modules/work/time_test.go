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

// TestTime covers TMS-31 over HTTP: timer and typed entries, corrections,
// totals, the closing rule, access and isolation.
func TestTime(t *testing.T) {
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
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "time-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Time " + name + suffix, OwnerUserID: users["admin"].ID})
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
	key, restricted := "TIM", "restricted"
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
	work.RegisterTimeRoutes(mux, svc, handler.NewTime(usecase.NewTime(tasks), nil), tokens, ids, resolver)

	type obj = map[string]any
	const get, post, patch, del = http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete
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
	task, other := create("timed"), create("other")
	at := func(task model.TaskDetail, tail string) string { return "/tasks/" + task.UUID.String() + tail }
	day := time.Now().UTC().AddDate(0, 0, -2).Truncate(24 * time.Hour)
	span := func(from, to int) obj {
		return obj{"started_at": day.Add(time.Duration(from) * time.Minute), "ended_at": day.Add(time.Duration(to) * time.Minute)}
	}

	call("lead", "a", patch, "/projects/"+p.UUID.String(), obj{"estimation_measure": "time_tracking"}, 200, nil)
	var config model.Config
	call("lead", "a", get, "/projects/"+p.UUID.String()+"/config", nil, 200, &config)
	var done, todo uuid.UUID
	for _, it := range config.Statuses.Items {
		switch {
		case it.Category != nil && *it.Category == model.CategoryDone:
			done = it.UUID
		case it.Category != nil && *it.Category == model.CategoryTodo:
			todo = it.UUID
		}
	}
	move := func(task model.TaskDetail, status uuid.UUID, want int) string {
		t.Helper()
		var cur model.TaskDetail
		call("lead", "a", get, at(task, ""), nil, 200, &cur)
		return call("eda", "a", patch, at(task, ""), obj{"version": cur.Version, "status_uuid": status}, want, nil)
	}
	if body := move(task, done, 400); !bytes.Contains([]byte(body), []byte("WORK_TIME_REQUIRED")) {
		t.Fatalf("closing without time: %s", body)
	}

	// Timer: one per person, closing needs a finished entry.
	call("ali", "a", post, at(task, "/timer"), nil, 403, nil)
	call("eda", "a", post, at(task, "/timer"), nil, 201, nil)
	call("eda", "a", post, at(other, "/timer"), nil, 409, nil)
	move(task, done, 400)
	var running model.Timer
	call("eda", "a", get, "/timer", nil, 200, &running)
	if running.Timer == nil || running.Timer.Task == nil || running.Timer.Task.UUID != task.UUID {
		t.Fatalf("running = %+v", running.Timer)
	}
	var stopped model.TimeEntry
	call("eda", "a", post, "/timer/stop", nil, 200, &stopped)
	call("eda", "a", post, "/timer/stop", nil, 404, nil)

	// Typed entries: checked, without overlap, adjacent ones allowed.
	call("eda", "a", post, at(task, "/time"), span(60, 30), 400, nil)
	call("eda", "a", post, at(task, "/time"), span(0, 25*60), 400, nil)
	call("eda", "a", post, at(task, "/time"), obj{"started_at": time.Now().Add(time.Hour), "ended_at": time.Now().Add(2 * time.Hour)}, 400, nil)
	var first, second, leads model.TimeEntry
	call("eda", "a", post, at(task, "/time"), span(0, 90), 201, &first)
	call("eda", "a", post, at(other, "/time"), span(60, 120), 409, nil)
	call("eda", "a", post, at(other, "/time"), span(90, 120), 201, &second)
	call("lead", "a", post, at(task, "/time"), span(0, 45), 201, &leads)

	// Corrections: the person or a manager.
	entry := func(e model.TimeEntry) string { return "/time-entries/" + e.UUID.String() }
	call("ali", "a", patch, entry(first), obj{"note": "x"}, 403, nil)
	call("eda", "a", patch, entry(leads), obj{"note": "x"}, 403, nil)
	call("eda", "a", patch, entry(first), span(0, 100), 409, nil)
	call("lead", "a", patch, entry(first), span(0, 60), 200, nil)
	call("eda", "b", patch, entry(first), obj{"note": "x"}, 404, nil)
	call("admin", "b", patch, entry(first), obj{"note": "x"}, 404, nil)
	call("admin", "b", get, at(task, "/time"), nil, 404, nil)

	var sums model.TaskTime
	call("ali", "a", get, at(task, "/time"), nil, 200, &sums)
	if want := int64(60*60+45*60) + *stopped.Seconds; sums.TotalSeconds != want || len(sums.ByUser) != 2 || len(sums.Entries) != 3 || sums.CanLog {
		t.Fatalf("task time = %+v, want %d", sums, want)
	}
	var totals model.ProjectTime
	call("ali", "a", get, "/projects/"+p.UUID.String()+"/time", nil, 200, &totals)
	if want := sums.TotalSeconds + 30*60; totals.TotalSeconds != want || len(totals.ByTask) != 2 {
		t.Fatalf("project time = %+v, want %d", totals, want)
	}

	// The closing rule holds for deletes, and a status of done accepts time.
	move(task, done, 200)
	call("lead", "a", del, entry(leads), nil, 200, nil)
	call("eda", "a", del, "/time-entries/"+stopped.UUID.String(), nil, 200, nil)
	call("eda", "a", del, entry(first), nil, 400, nil)
	move(task, todo, 200)
	call("eda", "a", del, entry(first), nil, 200, nil)

	// Deleting a task stops its timers and leaves it out of the totals.
	call("eda", "a", post, at(other, "/timer"), nil, 201, nil)
	call("eda", "a", del, at(other, ""), nil, 200, nil)
	running = model.Timer{}
	call("eda", "a", get, "/timer", nil, 200, &running)
	if running.Timer != nil {
		t.Fatalf("timer of a deleted task still runs: %+v", running.Timer)
	}
	call("eda", "a", get, "/projects/"+p.UUID.String()+"/time", nil, 200, &totals)
	if totals.TotalSeconds != 0 {
		t.Fatalf("totals = %+v", totals)
	}
}
