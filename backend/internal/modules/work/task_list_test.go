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

// TestTaskList covers TMS-26 over HTTP: filters, the order, saved views, bulk
// changes, who may do what, isolation, events and audit.
func TestTaskList(t *testing.T) {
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
	// lead manages the project, eda edits it, ali and can only view it;
	// outsider only uses the module.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "eda", "ali", "can", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "tasklist-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Task list " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "eda", "ali", "can", "outsider"} {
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
	checkAudit(t, orgs["a"], "work.projects.created", "work.projects.created", "work.projects.member_set", "work.projects.member_set", "work.projects.member_set", "work.projects.archived")
	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: d.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}
	if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil); err != nil {
		t.Fatal(err)
	}
	projects := usecase.NewProjects(pool, q, az, az)
	tasks := usecase.NewTasks(projects)
	restricted := "restricted"
	project := func(key string) model.ProjectDetail {
		t.Helper()
		p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &restricted, OwnerDepartmentUUID: &d.Uuid})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	mob, web := project("MOB"), project("WEB")
	for name, role := range map[string]string{"eda": authz.Editor, "ali": authz.Viewer, "can": authz.Viewer} {
		if _, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, mob.UUID, users[name].Uuid, model.MemberInput{Role: role}); err != nil {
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
	work.RegisterProjectRoutes(mux, svc, handler.NewProjects(projects, activity.NewRecorder(q, nil)), tokens, ids, resolver)
	work.RegisterTaskRoutes(mux, svc, handler.NewTasks(tasks, activity.NewRecorder(q, nil)), tokens, ids, resolver)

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

	config, err := usecase.NewConfig(projects).Project(ctx, orgs["a"], users["lead"].ID, mob.UUID)
	if err != nil {
		t.Fatal(err)
	}
	item := func(set model.ConfigSet, name string) uuid.UUID {
		t.Helper()
		i := slices.IndexFunc(set.Items, func(it model.ConfigItem) bool { return it.Name == name })
		if i < 0 {
			t.Fatalf("no %q in %+v", name, set.Items)
		}
		return set.Items[i].UUID
	}
	status := func(name string) uuid.UUID { return item(config.Statuses, name) }
	priority := func(name string) uuid.UUID { return item(config.Priorities, name) }
	base := "/projects/" + mob.UUID.String()
	create := func(project model.ProjectDetail, body obj) (out model.TaskDetail) {
		t.Helper()
		call("lead", "a", post, "/projects/"+project.UUID.String()+"/tasks", body, 201, &out)
		return out
	}
	edaID, aliID := users["eda"].Uuid, users["ali"].Uuid
	one := create(mob, obj{"title": "bir", "status_uuid": status("Devam ediyor"), "priority_uuid": priority("Acil"), "assignee_uuid": edaID, "due_date": "2026-12-30"})
	two := create(mob, obj{"title": "İki", "priority_uuid": priority("Düşük"), "assignee_uuid": aliID, "due_date": "2026-12-26"})
	three := create(mob, obj{"title": "üç", "status_uuid": status("Bitti")})
	four := create(mob, obj{"title": "dört", "story_points": 5, "parent_uuid": one.UUID})
	foreign := create(web, obj{"title": "web"})

	// Filters: any of the values of one, all of the filters together.
	list := func(as, query string) string {
		t.Helper()
		var page struct {
			Items []model.Task
			Total int
		}
		call(as, "a", get, base+"/tasks?"+query, nil, 200, &page)
		codes := []string{}
		for _, it := range page.Items {
			codes = append(codes, strings.TrimPrefix(it.Code, "MOB-"))
		}
		if page.Total != len(codes) {
			t.Fatalf("%s: total %d of %v", query, page.Total, codes)
		}
		return strings.Join(codes, " ")
	}
	for query, want := range map[string]string{
		"":        "4 3 2 1",
		"status=": "4 3 2 1",
		"status=" + status("Devam ediyor").String() + "," + status("Bitti").String(): "3 1",
		"priority=" + priority("Acil").String() + "," + priority("Düşük").String():   "2 1",
		"assignee=none":                      "4 3",
		"assignee=me":                        "2",
		"assignee=me,none":                   "4 3 2",
		"assignee=" + edaID.String() + ",me": "2 1",
		"assignee=" + edaID.String() + "&status=" + status("Bitti").String(): "",
		"sort=code":          "1 2 3 4",
		"sort=status":        "4 2 1 3",
		"sort=-status":       "3 1 4 2",
		"sort=priority":      "1 4 3 2",
		"sort=due_date":      "2 1 4 3",
		"sort=-due_date":     "1 2 4 3", // without a date last, both ways
		"sort=-story_points": "4 3 2 1",
		"sort=assignee":      "2 1 4 3",
	} {
		if got := list("ali", query); got != want {
			t.Errorf("%s = %q, want %q", query, got, want)
		}
	}
	list("ali", "sort=-title") // the order depends on the collation of the database
	list("ali", "sort=updated_at")
	for _, bad := range []string{"sort=x", "sort=code,title", "status=x", "status=none", "parent=" + one.UUID.String() + "," + two.UUID.String()} {
		call("ali", "a", get, base+"/tasks?"+bad, nil, 400, nil)
	}

	// Views: personal ones are for their owner, shared ones for the project.
	views := func(as string) (out []model.TaskView) {
		t.Helper()
		var page struct{ Items []model.TaskView }
		call(as, "a", get, base+"/task-views", nil, 200, &page)
		return page.Items
	}
	if raw := call("ali", "a", get, base+"/task-views", nil, 200, nil); !strings.Contains(raw, `"items":[]`) {
		t.Fatalf("no views = %s", raw)
	}
	filters := obj{"status": []uuid.UUID{status("Bitti")}, "assignee": []string{"me", "none"}, "root": true, "sort": "-due_date", "q": " x "}
	var mine, shared model.TaskView
	call("ali", "a", post, base+"/task-views", obj{"name": " Benim ", "filters": filters}, 201, &mine)
	if mine.Name != "Benim" || mine.Shared || !mine.CanEdit {
		t.Fatalf("personal view = %+v", mine)
	}
	call("ali", "a", post, base+"/task-views", obj{"name": "x", "shared": true, "filters": obj{}}, 403, nil)
	call("eda", "a", post, base+"/task-views", obj{"name": "x", "shared": true, "filters": obj{}}, 403, nil)
	call("lead", "a", post, base+"/task-views", obj{"name": "Ortak", "shared": true, "filters": obj{}}, 201, &shared)
	got := views("ali")
	if len(got) != 2 || got[0].UUID != shared.UUID || got[0].CanEdit || got[1].UUID != mine.UUID || !got[1].CanEdit {
		t.Fatalf("views of ali = %+v", got)
	}
	if f := got[1].Filters; f.Q != "x" || !f.Root || f.Sort != "-due_date" || !slices.Equal(f.Status, []uuid.UUID{status("Bitti")}) || !slices.Equal(f.Assignee, []string{"me", "none"}) {
		t.Fatalf("stored filters = %+v", f)
	}
	if got := views("can"); len(got) != 1 || got[0].UUID != shared.UUID {
		t.Fatalf("views of can = %+v", got)
	}
	if got := views("lead"); len(got) != 1 || !got[0].CanEdit {
		t.Fatalf("views of lead = %+v", got)
	}
	at := func(v model.TaskView) string { return base + "/task-views/" + v.UUID.String() }
	for i, bad := range []obj{
		{"filters": obj{}}, {"name": "x"}, {"name": " ", "filters": obj{}}, {"name": strings.Repeat("ş", 61), "filters": obj{}},
		{"name": "x", "filters": obj{"sort": "x"}}, {"name": "x", "filters": obj{"assignee": []string{"ali"}}}, {"name": "x", "filters": obj{"other": 1}},
		{"name": "x", "filters": obj{"assignee": slices.Repeat([]string{"me"}, 51)}},
	} {
		if raw := call("ali", "a", post, base+"/task-views", bad, 400, nil); raw == "" {
			t.Fatalf("bad view %d", i)
		}
	}
	call("ali", "a", patch, at(mine), obj{"filters": obj{"sort": "code"}}, 200, &mine)
	if mine.Name != "Benim" || mine.Filters.Sort != "code" {
		t.Fatalf("changed view = %+v", mine)
	}
	call("ali", "a", patch, at(mine), obj{"shared": true}, 400, nil)
	call("lead", "a", patch, at(mine), obj{"name": "x"}, 404, nil) // not even for a manager
	call("lead", "a", del, at(mine), nil, 404, nil)
	call("ali", "a", patch, at(shared), obj{"name": "x"}, 403, nil)
	call("ali", "a", del, at(shared), nil, 403, nil)
	call("lead", "a", patch, "/projects/"+web.UUID.String()+"/task-views/"+shared.UUID.String(), obj{"name": "x"}, 404, nil)
	call("lead", "a", patch, at(shared), obj{"name": "Herkes"}, 200, nil)
	for _, who := range [][2]string{{"outsider", "a"}, {"admin", "b"}} {
		call(who[0], who[1], get, base+"/task-views", nil, 404, nil)
		call(who[0], who[1], post, base+"/task-views", obj{"name": "x", "filters": obj{}}, 404, nil)
		call(who[0], who[1], del, at(shared), nil, 404, nil)
		call(who[0], who[1], post, base+"/tasks/bulk", obj{"task_uuids": []uuid.UUID{one.UUID}, "status_uuid": status("Bitti")}, 404, nil)
	}
	call("lead", "a", del, at(shared), nil, 200, nil)
	call("lead", "a", del, at(shared), nil, 404, nil)

	// Bulk: every task goes by its own rules.
	type result struct {
		Updated int
		Failed  []model.TaskBulkFailure
	}
	bulk := func(body obj, tasks ...model.TaskDetail) (out result) {
		t.Helper()
		for _, task := range tasks {
			prev, _ := body["task_uuids"].([]uuid.UUID)
			body["task_uuids"] = append(prev, task.UUID)
		}
		call("eda", "a", post, base+"/tasks/bulk", body, 200, &out)
		return out
	}
	read := func(task model.TaskDetail) (out model.TaskDetail) {
		t.Helper()
		call("ali", "a", get, "/tasks/"+task.UUID.String(), nil, 200, &out)
		return out
	}
	if got := bulk(obj{"status_uuid": status("İncelemede")}, one, two, two, foreign); got.Updated != 2 || len(got.Failed) != 1 || got.Failed[0].UUID != foreign.UUID || got.Failed[0].Code != "NOT_FOUND" {
		t.Fatalf("bulk status = %+v", got)
	}
	if read(one).Status.Name != "İncelemede" || read(two).Status.Name != "İncelemede" || read(two).Version != 2 {
		t.Fatal("the status was not changed once")
	}
	if got := bulk(obj{"status_uuid": status("İncelemede")}, one, two); got.Updated != 0 || len(got.Failed) != 0 || read(one).Version != 2 {
		t.Fatalf("nothing to change = %+v", got)
	}
	if got := bulk(obj{"priority_uuid": priority("Yüksek"), "assignee_uuid": nil}, one, two); got.Updated != 2 || read(two).Assignee != nil || read(two).Priority.Name != "Yüksek" {
		t.Fatalf("bulk priority = %+v", got)
	}
	if got := bulk(obj{"assignee_uuid": aliID}, three, four); got.Updated != 2 || read(four).Assignee == nil {
		t.Fatalf("bulk assignee = %+v", got)
	}

	// two waits for four, four for one: closing all of them needs no warning,
	// whatever their order. Alone they are refused.
	for _, pair := range [][2]model.TaskDetail{{two, four}, {four, one}} {
		call("eda", "a", http.MethodPut, "/tasks/"+pair[0].UUID.String()+"/dependencies/"+pair[1].UUID.String(), obj{"type": "blocked_by"}, 200, nil)
	}
	if got := bulk(obj{"status_uuid": status("Bitti")}, two); got.Updated != 0 || len(got.Failed) != 1 || got.Failed[0].Code != "WORK_TASK_BLOCKED" {
		t.Fatalf("blocked = %+v", got)
	}
	if got := bulk(obj{"status_uuid": status("Bitti")}, two, four, one); got.Updated != 3 || len(got.Failed) != 0 {
		t.Fatalf("closing a chain = %+v", got)
	}
	bulk(obj{"status_uuid": status("Yapılacak")}, one, two, four)
	if got := bulk(obj{"status_uuid": status("Bitti"), "ignore_blockers": true}, two); got.Updated != 1 {
		t.Fatalf("anyway = %+v", got)
	}

	for i, bad := range []obj{
		{"status_uuid": status("Bitti")},
		{"task_uuids": []uuid.UUID{one.UUID}},
		{"task_uuids": []uuid.UUID{one.UUID}, "status_uuid": priority("Acil")},
		{"task_uuids": slices.Repeat([]uuid.UUID{one.UUID}, 101), "status_uuid": status("Bitti")},
		{"task_uuids": []uuid.UUID{one.UUID}, "title": "x"},
	} {
		if raw := call("eda", "a", post, base+"/tasks/bulk", bad, 400, nil); raw == "" {
			t.Fatalf("bad bulk %d", i)
		}
	}
	call("ali", "a", post, base+"/tasks/bulk", obj{"task_uuids": []uuid.UUID{one.UUID}, "status_uuid": status("Bitti")}, 403, nil)

	// Every changed task has its event, a shared view is a change of the project.
	var updated, viewEvents int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE event_name = 'work.task.updated' AND payload::text LIKE '%"status"%'),
		count(*) FILTER (WHERE event_name = 'work.project.updated' AND payload::text LIKE '%task_views%') FROM outbox_events WHERE organization_id = $1`, orgs["a"]).Scan(&updated, &viewEvents); err != nil {
		t.Fatal(err)
	}
	if updated != 9 || viewEvents != 3 {
		t.Fatalf("%d status events, want 9; %d view events, want 3", updated, viewEvents)
	}

	// Archived: read-only, but personal views still work.
	if _, _, err := projects.SetArchived(ctx, orgs["a"], users["lead"].ID, mob.UUID, true); err != nil {
		t.Fatal(err)
	}
	call("eda", "a", post, base+"/tasks/bulk", obj{"task_uuids": []uuid.UUID{one.UUID}, "status_uuid": status("Bitti")}, 409, nil)
	call("lead", "a", post, base+"/task-views", obj{"name": "x", "shared": true, "filters": obj{}}, 409, nil)
	call("ali", "a", del, at(mine), nil, 200, nil)

	// Personal views leave with their owner.
	call("can", "a", post, base+"/task-views", obj{"name": "x", "filters": obj{}}, 201, nil)
	if _, err := pool.Exec(ctx, "DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", orgs["a"], users["can"].ID); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM work_task_views WHERE organization_id = $1", orgs["a"]).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d views left (%v)", left, err)
	}
}
