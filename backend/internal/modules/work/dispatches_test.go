package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/live"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// TestDispatches covers TMS-61 over HTTP, with the access cache on: who may
// dispatch, what a department sees and changes, every way a dispatch ends,
// private projects, joining a department, isolation, events and audit.
func TestDispatches(t *testing.T) {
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
	// lead manages Yazılım for good and temp for a week. eda edits the project,
	// mia only manages its members. ali is in Destek, tuna in a team of Destek,
	// fatma in Finans and outsider nowhere.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	members := []string{"lead", "temp", "eda", "mia", "ali", "tuna", "fatma", "outsider"}
	for _, name := range append([]string{"admin"}, members...) {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "dispatch-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		must(err)
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Dispatch " + name + suffix, OwnerUserID: users["admin"].ID})
		must(err)
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
		orgs[o.UUID.String()] = o.ID // the live channels name it so
	}
	org := orgs["a"]
	for _, m := range members {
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
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		must(err)
	}

	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	az, err := authz.New(pool, q, rdb, "test")
	must(err)
	departments := map[string]db.Department{}
	for _, name := range []string{"Yazılım", "Destek", "Finans"} {
		departments[name], err = q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org, Name: name, AiEnabled: true})
		must(err)
	}
	owner := authz.Object{Type: authz.TypeDepartment, ID: departments["Yazılım"].ID}
	must(az.Write(ctx, q, org, []authz.Tuple{{Object: owner, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}}, nil))
	now := time.Now()
	_, err = az.Grant(ctx, q, org, authz.Tuple{Object: owner, Relation: authz.Manager, Subject: authz.User(users["temp"].ID)}, authz.Window{StartsAt: now.Add(-time.Minute), ExpiresAt: now.Add(7 * 24 * time.Hour)})
	must(err)
	var role int64
	must(pool.QueryRow(ctx, `INSERT INTO work_roles (organization_id, department_id, name, permissions) VALUES ($1, $2, 'Üyeler', '{view,manage_members}') RETURNING id`, org, owner.ID).Scan(&role))
	must(az.Write(ctx, q, org, []authz.Tuple{{Object: owner, Relation: authz.Custom, Subject: authz.User(users["mia"].ID), Role: role}}, nil))
	for name, department := range map[string]string{"ali": "Destek", "fatma": "Finans"} {
		exec(`INSERT INTO department_members (organization_id, department_id, user_id) VALUES ($1, $2, $3)`, org, departments[department].ID, users[name].ID)
	}
	var team int64
	must(pool.QueryRow(ctx, `INSERT INTO teams (organization_id, name, department_id) VALUES ($1, 'Ekip', $2) RETURNING id`, org, departments["Destek"].ID).Scan(&team))
	exec(`INSERT INTO team_members (organization_id, team_id, user_id, role) VALUES ($1, $2, $3, 'member')`, org, team, users["tuna"].ID)

	projects := usecase.NewProjects(pool, q, az, az)
	tasks := usecase.NewTasks(projects)
	software := departments["Yazılım"].Uuid
	project := func(key, privacy string) model.ProjectDetail {
		t.Helper()
		p, err := projects.Create(ctx, org, users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &privacy, OwnerDepartmentUUID: &software})
		must(err)
		return p
	}
	mob := project("MOB", "restricted")
	_, _, err = projects.SetMember(ctx, org, users["lead"].ID, mob.UUID, users["eda"].Uuid, model.MemberInput{Role: authz.Editor})
	must(err)

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	mux := http.NewServeMux()
	svc, rec := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: true, orgs["b"]: true}}), activity.NewRecorder(q, nil)
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	work.RegisterProjectRoutes(mux, svc, handler.NewProjects(projects, rec), tokens, ids, resolver)
	work.RegisterConfigRoutes(mux, svc, handler.NewConfig(usecase.NewConfig(projects), rec), tokens, ids, resolver)
	work.RegisterTaskRoutes(mux, svc, handler.NewTasks(tasks, rec), tokens, ids, resolver)

	type obj = map[string]any
	const get, post, put, patch, del = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete
	in := "a"
	call := func(as, method, path string, body any, want int, dst any) string {
		t.Helper()
		raw := []byte{}
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "/v1/work"+path, bytes.NewReader(raw))
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, in)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s %s in %s = %d, want %d: %s", as, method, path, in, rr.Code, want, rr.Body)
		}
		if dst != nil {
			must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}))
		}
		return rr.Body.String()
	}
	path := func(task model.TaskDetail) string { return "/tasks/" + task.UUID.String() }
	to := func(task model.TaskDetail, department string) string {
		return path(task) + "/dispatches/" + departments[department].Uuid.String()
	}
	create := func(p model.ProjectDetail, body obj) (out model.TaskDetail) {
		t.Helper()
		call("lead", post, "/projects/"+p.UUID.String()+"/tasks", body, 201, &out)
		return out
	}
	read := func(as string, task model.TaskDetail) (out model.TaskDetail) {
		t.Helper()
		call(as, get, path(task), nil, 200, &out)
		return out
	}
	change := func(as string, task model.TaskDetail, body obj, want int) (out model.TaskDetail) {
		t.Helper()
		body["version"] = read("lead", task).Version
		var dst any
		if want == 200 {
			dst = &out
		}
		call(as, patch, path(task), body, want, dst)
		return out
	}
	var config model.Config
	loadConfig := func() { call("lead", get, "/projects/"+mob.UUID.String()+"/config", nil, 200, &config) }
	loadConfig()
	status := func(name string) uuid.UUID {
		t.Helper()
		i := slices.IndexFunc(config.Statuses.Items, func(it model.ConfigItem) bool { return it.Name == name })
		if i < 0 {
			t.Fatalf("no status %q in %+v", name, config.Statuses.Items)
		}
		return config.Statuses.Items[i].UUID
	}

	parent := create(mob, obj{"title": "Gizli üst"})
	task := create(mob, obj{"title": "Sevk", "description": "Metin", "parent_uuid": parent.UUID})
	child := create(mob, obj{"title": "Gizli alt", "parent_uuid": task.UUID})
	sibling := create(mob, obj{"title": "Gizli engel"})
	call("lead", put, path(task)+"/dependencies/"+sibling.UUID.String(), obj{"type": "blocked_by"}, 200, nil)
	call("lead", put, path(task)+"/dependencies/"+child.UUID.String(), obj{"type": "blocks"}, 200, nil)
	call("ali", get, path(task), nil, 404, nil) // and the empty answer is cached

	// Only who edits the project and manages its members, for good.
	for _, as := range []string{"eda", "mia", "temp"} {
		if got := read(as, task); got.CanDispatch {
			t.Errorf("%s sees can_dispatch", as)
		}
		call(as, put, to(task, "Destek"), nil, 403, nil)
	}
	call("outsider", put, to(task, "Destek"), nil, 404, nil)
	if !read("lead", task).CanDispatch {
		t.Error("lead does not see can_dispatch")
	}
	call("lead", put, to(task, "Yazılım"), nil, 400, nil)
	call("lead", put, path(task)+"/dispatches/"+uuid.NewString(), nil, 400, nil)
	var got model.TaskDetail
	call("lead", put, to(task, "Destek"), nil, 200, &got)
	call("lead", put, to(task, "Destek"), nil, 200, nil) // again: nothing
	call("lead", put, to(task, "Finans"), nil, 200, &got)
	if len(got.Dispatches) != 2 || got.Dispatches[0].Department.Name != "Destek" || got.Parent == nil || got.ViaDispatch || got.Version != 1 {
		t.Fatalf("dispatched = %+v", got)
	}

	// The department sees that task and nothing else of the project.
	for _, as := range []string{"ali", "tuna", "fatma"} {
		body := call(as, get, path(task), nil, 200, &got)
		if strings.Contains(body, "Gizli") || got.Parent != nil || got.Subtasks != 0 || got.OpenBlockers != 0 || len(got.BlockedBy)+len(got.Blocks) != 0 {
			t.Fatalf("%s sees other tasks: %s", as, body)
		}
		if got.Description != "Metin" || !got.ViaDispatch || got.CanEdit || !got.CanWork || got.CanDispatch || len(got.Statuses) != len(config.Statuses.Items) {
			t.Fatalf("%s sees %+v", as, got)
		}
		for _, hidden := range []string{"/projects/" + mob.UUID.String(), "/projects/" + mob.UUID.String() + "/tasks", "/projects/" + mob.UUID.String() + "/config", path(parent), path(child), path(sibling)} {
			call(as, get, hidden, nil, 404, nil)
		}
	}
	list := func(as string) (codes []string) {
		t.Helper()
		var page struct {
			Items []model.DispatchedTask
			Meta  struct{ Total int64 }
		}
		body := call(as, get, "/dispatched-tasks?limit=10", nil, 200, &page)
		if as != "lead" && strings.Contains(body, "Gizli") {
			t.Errorf("list of %s: %s", as, body)
		}
		for _, it := range page.Items {
			if it.Project.Name != "MOB" && it.Project.Name != "INT" {
				t.Errorf("project = %+v", it.Project)
			}
			codes = append(codes, it.Code)
		}
		return codes
	}
	if got := list("ali"); !slices.Equal(got, []string{task.Code}) {
		t.Fatalf("dispatched to ali = %v", got)
	}
	if got := list("outsider"); len(got) != 0 {
		t.Fatalf("dispatched to outsider = %v", got)
	}

	// It moves the task on and assigns it; the rest is up to the project.
	for _, bad := range []obj{{"title": "x"}, {"description": ""}, {"due_date": nil}, {"start_date": "2026-12-24"}, {"parent_uuid": nil}, {"parent_uuid": sibling.UUID}, {"label_uuids": []string{}}, {"priority_uuid": uuid.New()}} {
		change("ali", task, bad, 403)
	}
	call("ali", del, path(task), nil, 403, nil)
	call("ali", put, path(task)+"/dependencies/"+sibling.UUID.String(), obj{"type": "blocks"}, 403, nil)
	call("ali", put, to(task, "Finans"), nil, 403, nil)
	call("ali", del, to(task, "Destek"), nil, 403, nil)
	change("ali", task, obj{"assignee_uuid": users["outsider"].Uuid}, 400)
	if got := change("ali", task, obj{"assignee_uuid": users["tuna"].Uuid}, 200); got.Assignee == nil || got.Assignee.Name != "tuna" || got.Parent != nil {
		t.Fatalf("assigned = %+v", got)
	}
	// The warning about open blockers does not name them.
	call("ali", patch, path(task), obj{"version": read("lead", task).Version, "status_uuid": status("Devam ediyor")}, 409, nil)
	if body := call("ali", patch, path(task), obj{"version": read("lead", task).Version, "status_uuid": status("Devam ediyor")}, 409, nil); !strings.Contains(body, "WORK_TASK_BLOCKED") ||
		strings.Contains(body, "Gizli") || strings.Contains(body, sibling.UUID.String()) || strings.Contains(body, sibling.Code) {
		t.Fatalf("blocked = %s", body)
	}
	change("ali", task, obj{"status_uuid": status("Devam ediyor"), "ignore_blockers": true}, 200)

	// Comments, mentions, notifications and the live channel follow.
	call("ali", post, path(task)+"/comments", obj{"body": "Bakıyoruz", "mention_uuids": []uuid.UUID{users["tuna"].Uuid, users["lead"].Uuid}}, 201, nil)
	call("lead", post, path(task)+"/comments", obj{"body": "x", "mention_uuids": []uuid.UUID{users["outsider"].Uuid}}, 400, nil)

	// The activity (TMS-29) tells the department nothing about other tasks.
	call("lead", patch, path(task), obj{"version": read("lead", task).Version, "parent_uuid": nil}, 200, nil)
	call("lead", patch, path(task), obj{"version": read("lead", task).Version, "parent_uuid": parent.UUID, "title": "Sevk 2"}, 200, nil)
	history := func(as, query string) (out []string, total int64) {
		t.Helper()
		var page struct {
			Items []model.TaskActivity
			Total int64
		}
		call(as, get, path(task)+"/activity"+query, nil, 200, &page)
		for _, it := range page.Items {
			if it.Actor == nil {
				t.Fatalf("no actor: %+v", it)
			}
			out = append(out, strings.TrimSpace(it.Actor.Name+" "+it.Action+" "+strings.Join(it.ChangedFields, ",")))
		}
		return out, page.Total
	}
	seen := []string{"ali comment_added", "ali updated status", "ali updated assignee", "lead dispatched", "lead dispatched"}
	want := append([]string{"lead updated title,parent", "lead updated parent"}, seen...)
	want = append(want, "lead dependency_added", "lead dependency_added", "lead created")
	if got, total := history("lead", ""); !slices.Equal(got, want) || total != int64(len(want)) {
		t.Fatalf("activity for lead = %v (%d)", got, total)
	}
	want = append(append([]string{"lead updated title"}, seen...), "lead created")
	if got, total := history("ali", ""); !slices.Equal(got, want) || total != int64(len(want)) {
		t.Fatalf("activity for ali = %v (%d)", got, total)
	}
	if got, total := history("ali", "?limit=1&offset=1"); !slices.Equal(got, want[1:2]) || total != int64(len(want)) {
		t.Fatalf("second page = %v (%d)", got, total)
	}
	call("outsider", get, path(task)+"/activity", nil, 404, nil)
	in = "b"
	call("admin", get, path(task)+"/activity", nil, 404, nil)
	in = "a"

	facts := usecase.TaskFacts{Queries: q, Checker: az}
	channels := live.Authorizer{Resolver: resolver, Queries: q, Work: svc, Checker: az, Tasks: facts, Projects: live.DBProjectResolver{Queries: q}}
	follows := func(as string, task model.TaskDetail, want bool) {
		t.Helper()
		if ok, err := facts.CanView(ctx, org, users[as].ID, task.UUID); err != nil || ok != want {
			t.Errorf("CanView of %s = %v, %v", as, ok, err)
		}
		if ok, err := channels.CanSubscribeChannel(ctx, users[as].Uuid, false, realtime.WorkTaskChannel(orgUUIDs["a"], task.UUID)); err != nil || ok != want {
			t.Errorf("task channel for %s = %v, %v", as, ok, err)
		}
	}
	follows("ali", task, true)
	follows("outsider", task, false)
	if ok, err := channels.CanSubscribeChannel(ctx, users["ali"].Uuid, false, realtime.WorkProjectChannel(orgUUIDs["a"], mob.UUID)); err != nil || ok {
		t.Errorf("project channel for ali = %v, %v", ok, err)
	}

	// Withdrawing leaves the other department; an assignee who sees the task no
	// more is taken off it, and a temporary manager may do it.
	call("temp", del, to(task, "Finans"), nil, 200, &got)
	if len(got.Dispatches) != 1 || got.Assignee == nil {
		t.Fatalf("after Finans = %+v", got)
	}
	call("fatma", get, path(task), nil, 404, nil)
	read("ali", task)
	call("lead", put, to(task, "Finans"), nil, 200, nil)
	call("lead", del, to(task, "Destek"), nil, 200, &got)
	if got.Assignee != nil || len(got.Dispatches) != 1 {
		t.Fatalf("after Destek = %+v", got)
	}
	call("lead", del, to(task, "Destek"), nil, 200, nil) // again: nothing
	call("ali", get, path(task), nil, 404, nil)
	follows("ali", task, false)
	change("lead", task, obj{"assignee_uuid": users["eda"].Uuid}, 200)
	call("lead", del, to(task, "Finans"), nil, 200, &got)
	if got.Assignee == nil { // sees the project
		t.Fatal("eda was taken off the task")
	}

	// Closing ends it for good; the answer to the change itself still comes.
	dispatched := func(title string, p model.ProjectDetail, body obj) model.TaskDetail {
		t.Helper()
		body["title"] = title
		out := create(p, body)
		call("lead", put, to(out, "Destek"), nil, 200, nil)
		read("ali", out)
		return out
	}
	ended := func(task model.TaskDetail, reason string) {
		t.Helper()
		call("ali", get, path(task), nil, 404, nil)
		var got string
		must(pool.QueryRow(ctx, `SELECT d.end_reason FROM work_task_dispatches d JOIN work_tasks t ON t.id = d.task_id WHERE t.uuid = $1 ORDER BY d.id DESC LIMIT 1`, task.UUID).Scan(&got))
		if got != reason {
			t.Errorf("%s ended by %q, want %q", task.Title, got, reason)
		}
	}
	exec(`UPDATE work_projects SET estimation_measure = 'story_points' WHERE uuid = $1`, mob.UUID)
	points := dispatched("Puan", mob, obj{})
	change("ali", points, obj{"assignee_uuid": users["ali"].Uuid}, 200)
	change("ali", points, obj{"status_uuid": status("Bitti")}, 400) // TMS-30
	if got := change("ali", points, obj{"status_uuid": status("Bitti"), "story_points": 3}, 200); got.Status.Name != "Bitti" || got.CanWork || len(got.Dispatches) != 0 || got.Assignee == nil {
		t.Fatalf("closed = %+v", got)
	}
	ended(points, "closed")
	change("lead", points, obj{"status_uuid": status("Yapılacak")}, 200)
	ended(points, "closed") // opening it again gives nothing back
	exec(`UPDATE work_projects SET estimation_measure = NULL WHERE uuid = $1`, mob.UUID)

	deleted := dispatched("Silinen", mob, obj{})
	under := create(mob, obj{"title": "Silinenin altı", "parent_uuid": deleted.UUID})
	call("lead", put, to(under, "Destek"), nil, 200, nil)
	call("lead", del, path(deleted), nil, 200, nil)
	ended(deleted, "deleted")
	ended(under, "deleted")

	closed := create(mob, obj{"title": "Kapalı", "status_uuid": status("Bitti")})
	if read("lead", closed).CanDispatch {
		t.Error("can_dispatch on a closed task")
	}
	if body := call("lead", put, to(closed, "Destek"), nil, 409, nil); !strings.Contains(body, "WORK_TASK_CLOSED") {
		t.Error(body)
	}

	// A status that becomes a closed one, and a new list that moves the task.
	saveStatuses := func(edit func(items []model.ConfigItemInput) []model.ConfigItemInput, replacements ...model.Replacement) {
		t.Helper()
		var company model.Config
		scope := "/scopes/organization/" + orgUUIDs["a"].String() + "/config"
		call("admin", get, scope, nil, 200, &company)
		items := []model.ConfigItemInput{}
		for _, it := range company.Statuses.Items {
			items = append(items, model.ConfigItemInput{UUID: &it.UUID, Name: it.Name, Color: it.Color, Category: it.Category})
		}
		body := model.ConfigSetInput{Version: company.Statuses.Version, Items: edit(items), Replacements: replacements}
		call("admin", put, scope+"/status", body, 200, nil)
		loadConfig()
	}
	find := func(items []model.ConfigItemInput, name string) int {
		return slices.IndexFunc(items, func(it model.ConfigItemInput) bool { return it.Name == name })
	}
	review, doing := dispatched("Kategori", mob, obj{"status_uuid": status("İncelemede")}), dispatched("Taşınan", mob, obj{"status_uuid": status("Devam ediyor")})
	stays := dispatched("Kalan", mob, obj{})
	done := model.CategoryDone
	saveStatuses(func(items []model.ConfigItemInput) []model.ConfigItemInput {
		items[find(items, "İncelemede")].Category = &done
		return items
	})
	ended(review, "closed")
	read("ali", doing)
	gone := status("Devam ediyor")
	saveStatuses(func(items []model.ConfigItemInput) []model.ConfigItemInput {
		i := find(items, "Devam ediyor")
		return slices.Delete(items, i, i+1)
	}, model.Replacement{UUID: gone, Name: "Bitti"})
	ended(doing, "closed")
	read("ali", stays)

	// A private project pauses it and takes no new one.
	private, restricted := "private", "restricted"
	privacy := func(p *string) {
		t.Helper()
		_, err := projects.Update(ctx, org, users["admin"].ID, mob.UUID, model.ProjectInput{Privacy: p})
		must(err)
	}
	other := create(mob, obj{"title": "Yeni"})
	privacy(&private)
	call("ali", get, path(stays), nil, 404, nil)
	if body := call("admin", put, to(other, "Destek"), nil, 409, nil); !strings.Contains(body, "WORK_PROJECT_PRIVATE") {
		t.Error(body)
	}

	// Joining the department, or a team in it, hands out the task: that needs
	// the project too, even while it is paused.
	must(az.Write(ctx, q, org, []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: departments["Destek"].ID}, Relation: authz.Manager, Subject: authz.User(users["outsider"].ID)}}, nil))
	joins := func(want error) {
		t.Helper()
		as := orgctx.WithScope(ctx, orgctx.Scope{ID: org, MemberRoles: []string{orgctx.RoleMember}, Permissions: []string{rbac.PermTenantWorkAccess}})
		as = authctx.WithPrincipal(as, authctx.Principal{UserInternal: users["outsider"].ID})
		for _, o := range []authz.Object{{Type: authz.TypeDepartment, ID: departments["Destek"].ID}, {Type: authz.TypeTeam, ID: team}} {
			if err := authz.MayAddMembers(as, q, org, o); !errors.Is(err, want) {
				t.Errorf("joining the %s = %v, want %v", o.Type, err, want)
			}
		}
	}
	joins(authz.ErrMembersForbidden)
	privacy(&restricted)
	read("ali", stays)
	joins(authz.ErrMembersForbidden)

	// Everybody sees an internal project; the dispatch lets them work.
	open := project("INT", "internal")
	inner := create(open, obj{"title": "Açık", "parent_uuid": create(open, obj{"title": "Üst"}).UUID})
	if got := read("ali", inner); got.CanWork || got.ViaDispatch || got.Parent == nil {
		t.Fatalf("internal = %+v", got)
	}
	change("ali", inner, obj{"story_points": 1}, 403)
	call("lead", put, to(inner, "Destek"), nil, 200, nil)
	if got := change("ali", inner, obj{"story_points": 1}, 200); !got.CanWork || got.CanEdit || got.ViaDispatch || got.Parent == nil || *got.StoryPoints != 1 {
		t.Fatalf("internal and dispatched = %+v", got)
	}
	change("fatma", inner, obj{"story_points": 2}, 403)
	if got := list("ali"); !slices.Equal(got, []string{inner.Code, stays.Code}) {
		t.Fatalf("dispatched to ali = %v", got)
	}

	// An archived project is read only.
	_, _, err = projects.SetArchived(ctx, org, users["lead"].ID, mob.UUID, true)
	must(err)
	if got := read("ali", stays); got.CanWork || len(got.Statuses) != 0 {
		t.Fatalf("archived = %+v", got)
	}
	call("ali", patch, path(stays), obj{"version": 1, "story_points": 1}, 409, nil)
	call("lead", put, to(stays, "Finans"), nil, 409, nil)
	call("lead", del, to(stays, "Destek"), nil, 409, nil)
	_, _, err = projects.SetArchived(ctx, org, users["lead"].ID, mob.UUID, false)
	must(err)
	call("lead", del, to(stays, "Destek"), nil, 200, nil)
	call("lead", del, to(inner, "Destek"), nil, 200, nil)
	joins(nil)

	// Another organization finds none of it.
	call("lead", put, to(stays, "Destek"), nil, 200, nil)
	in = "b"
	call("admin", get, path(stays), nil, 404, nil)
	call("admin", put, to(stays, "Destek"), nil, 404, nil)
	call("admin", del, to(stays, "Destek"), nil, 404, nil)
	if got := list("admin"); len(got) != 0 {
		t.Fatalf("dispatched in b = %v", got)
	}
	in = "a"

	// One event and one record for each change, none for a repeated one.
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		must(pool.QueryRow(ctx, sql, args...).Scan(&n))
		return n
	}
	const events = `SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND payload->>'entity_uuid' = $2::text AND payload::text LIKE '%"dispatches"%'`
	if n := count(events, org, task.UUID.String()); n != 6 {
		t.Errorf("events = %d", n)
	}
	for _, table := range []string{"work_audit_events", "activity_events"} {
		for action, want := range map[string]int{"work.tasks.dispatched": 3, "work.tasks.dispatch_withdrawn": 3} {
			if n := count(`SELECT count(*) FROM `+table+` WHERE organization_id = $1 AND resource_uuid = $2 AND action = $3`, org, task.UUID, action); n != want {
				t.Errorf("%s in %s = %d, want %d", action, table, n, want)
			}
		}
	}
}
