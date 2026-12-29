package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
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

// TestTasks covers TMS-22 and TMS-23 over HTTP: codes, subtasks, fields,
// dependencies, access, isolation, events, and the tasks that move when their sets change.
func TestTasks(t *testing.T) {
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
	// lead manages both departments, eda edits the project, ali only views it,
	// outsider only uses the module.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "eda", "ali", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "task-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Task " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "eda", "ali", "outsider"} {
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
	checkAudit(t, orgs["a"], "work.projects.created", "work.projects.created", "work.projects.member_set", "work.projects.member_set", "work.projects.archived", "work.projects.updated")
	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	departments := map[string]uuid.UUID{}
	for _, name := range []string{"Yazılım", "Satış"} {
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: name, AiEnabled: true})
		if err != nil {
			t.Fatal(err)
		}
		departments[name] = d.Uuid
		manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: d.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}
		if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil); err != nil {
			t.Fatal(err)
		}
	}
	projects := usecase.NewProjects(pool, q, az, az)
	restricted, software := "restricted", departments["Yazılım"]
	project := func(key string) model.ProjectDetail {
		t.Helper()
		p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &restricted, OwnerDepartmentUUID: &software})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	mob, web := project("MOB"), project("WEB")
	for name, role := range map[string]string{"eda": authz.Editor, "ali": authz.Viewer} {
		if _, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, mob.UUID, users[name].Uuid, model.MemberInput{Role: role}); err != nil {
			t.Fatal(err)
		}
	}

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	enabled := map[int64]bool{orgs["a"]: true, orgs["b"]: true}
	svc, rec := usecase.New(stubEntitlements{enabled: enabled}), activity.NewRecorder(q, nil)
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	work.RegisterProjectRoutes(mux, svc, handler.NewProjects(projects, rec), tokens, ids, resolver)
	work.RegisterConfigRoutes(mux, svc, handler.NewConfig(usecase.NewConfig(projects), rec), tokens, ids, resolver)
	work.RegisterTaskRoutes(mux, svc, handler.NewTasks(usecase.NewTasks(projects), rec), tokens, ids, resolver)

	type obj = map[string]any
	const get, post, put, patch, del = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete
	send := func(as, org, method, path string, body any) *httptest.ResponseRecorder {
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
		return rr
	}
	call := func(as, org, method, path string, body any, want int, dst any) string {
		t.Helper()
		rr := send(as, org, method, path, body)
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
	config := func(path string) (c model.Config) {
		t.Helper()
		call("lead", "a", get, path, nil, 200, &c)
		return c
	}
	item := func(set model.ConfigSet, name string) uuid.UUID {
		t.Helper()
		i := slices.IndexFunc(set.Items, func(it model.ConfigItem) bool { return it.Name == name })
		if i < 0 {
			t.Fatalf("no %q in %+v", name, set.Items)
		}
		return set.Items[i].UUID
	}
	list := func(p model.ProjectDetail) string { return "/projects/" + p.UUID.String() + "/tasks" }
	create := func(p model.ProjectDetail, body obj) (out model.TaskDetail) {
		t.Helper()
		call("lead", "a", post, list(p), body, 201, &out)
		return out
	}
	path := func(task model.TaskDetail) string { return "/tasks/" + task.UUID.String() }
	read := func(task model.TaskDetail) (out model.TaskDetail) {
		t.Helper()
		call("ali", "a", get, path(task), nil, 200, &out)
		return out
	}
	change := func(task model.TaskDetail, body obj, want int) (out model.TaskDetail) {
		t.Helper()
		body["version"] = read(task).Version
		var dst any
		if want == 200 {
			dst = &out
		}
		call("eda", "a", patch, path(task), body, want, dst)
		return out
	}
	titles := func(as, query string) []string {
		t.Helper()
		var page struct{ Items []model.Task }
		call(as, "a", get, list(mob)+query, nil, 200, &page)
		out := []string{}
		for _, it := range page.Items {
			out = append(out, it.Title)
		}
		return out
	}

	company := "/scopes/organization/" + orgUUIDs["a"].String() + "/config"
	mobConfig, deptConfig := "/projects/"+mob.UUID.String()+"/config", "/scopes/department/"+software.String()+"/config"
	labelItem := func(name string) obj { return obj{"name": name, "color": "#ef4444"} }
	call("admin", "a", put, company+"/label", obj{"version": 1, "items": []obj{labelItem("Hata"), labelItem("Tasarım")}}, 200, nil)
	base := config(mobConfig)

	// Codes count per project; a new task gets the starting status and priority.
	a := create(mob, obj{"title": "  Giriş ekranı "})
	if a.Code != "MOB-1" || a.Title != "Giriş ekranı" || a.Status.Name != "Yapılacak" || a.Priority.Name != "Normal" || a.Version != 1 || !a.CanEdit || a.Project.Key != "MOB" {
		t.Fatalf("first task = %+v", a)
	}
	b := create(mob, obj{
		"title": "Şifre alanı", "description": "**Not**", "parent_uuid": a.UUID, "assignee_uuid": users["ali"].Uuid,
		"status_uuid": item(base.Statuses, "İncelemede"), "priority_uuid": item(base.Priorities, "Acil"),
		"label_uuids": []uuid.UUID{item(base.Labels, "Hata"), item(base.Labels, "Hata")}, "start_date": "2026-12-24", "due_date": "2026-12-31",
	})
	if b.Code != "MOB-2" || b.Parent == nil || b.Parent.Code != "MOB-1" || b.Assignee == nil || b.Assignee.Name != "ali" || *b.Status.Category != "in_review" ||
		len(b.Labels) != 1 || *b.StartDate != "2026-12-24" || *b.DueDate != "2026-12-31" || b.Description != "**Not**" {
		t.Fatalf("subtask = %+v", b)
	}
	if first := create(web, obj{"title": "Web"}); first.Code != "WEB-1" {
		t.Fatalf("code = %s", first.Code)
	}
	if got := read(a); got.Subtasks != 1 || got.CanEdit {
		t.Fatalf("parent for a viewer = %+v", got)
	}

	// Access follows the project.
	call("ali", "a", post, list(mob), obj{"title": "x"}, 403, nil)
	call("ali", "a", patch, path(a), obj{"version": 1, "title": "x"}, 403, nil)
	call("ali", "a", del, path(a), nil, 403, nil)
	call("outsider", "a", get, list(mob), nil, 404, nil)
	call("outsider", "a", get, path(a), nil, 404, nil)
	call("outsider", "a", post, list(mob), obj{"title": "x"}, 404, nil)
	for _, m := range []string{get, del} {
		call("admin", "b", m, path(a), nil, 404, nil)
	}
	call("admin", "b", patch, path(a), obj{"version": 1, "title": "x"}, 404, nil)
	call("admin", "b", get, list(mob), nil, 404, nil)
	call("admin", "b", post, list(mob), obj{"title": "x"}, 404, nil)

	// What a task may not be.
	for i, bad := range []obj{
		{},
		{"title": " "},
		{"title": strings.Repeat("ş", 301)},
		{"title": "x", "start_date": "2026-12-25", "due_date": "2026-12-24"},
		{"title": "x", "due_date": "24.12.2026"},
		{"title": "x", "status_uuid": item(base.Priorities, "Acil")},
		{"title": "x", "label_uuids": []uuid.UUID{uuid.New()}},
		{"title": "x", "assignee_uuid": users["outsider"].Uuid},
		{"title": "x", "parent_uuid": uuid.New()},
		{"title": "x", "number": 7},
	} {
		if rr := send("lead", "a", post, list(mob), bad); rr.Code != 400 {
			t.Fatalf("bad task %d = %d: %s", i, rr.Code, rr.Body)
		}
	}
	call("lead", "a", post, list(web), obj{"title": "x", "parent_uuid": a.UUID}, 400, nil) // a parent of another project

	// Changes name the version they have seen; null clears a field.
	call("eda", "a", patch, path(b), obj{"title": "x"}, 400, nil)
	call("eda", "a", patch, path(b), obj{"version": 9, "title": "x"}, 409, nil)
	if got := change(b, obj{"title": "Şifre alanı"}, 200); got.Version != 1 { // no change, no event
		t.Fatalf("version = %d", got.Version)
	}
	change(b, obj{"due_date": "2026-12-01"}, 400)
	got := change(b, obj{"assignee_uuid": nil, "due_date": nil, "label_uuids": []string{}, "status_uuid": item(base.Statuses, "Bitti")}, 200)
	if got.Assignee != nil || got.DueDate != nil || got.StartDate == nil || len(got.Labels) != 0 || got.Status.Name != "Bitti" || got.Version != 2 || got.Parent == nil {
		t.Fatalf("changed task = %+v", got)
	}

	// Subtasks go as deep as needed, but never below themselves.
	deep := b
	for i := range 50 {
		deep = create(mob, obj{"title": fmt.Sprint("Derin ", i), "parent_uuid": deep.UUID})
	}
	change(a, obj{"parent_uuid": deep.UUID}, 400)
	change(a, obj{"parent_uuid": a.UUID}, 400)
	if got := titles("ali", "?parent=none"); !slices.Equal(got, []string{"Giriş ekranı"}) {
		t.Fatalf("roots = %v", got)
	}
	if got := titles("ali", "?parent="+a.UUID.String()); !slices.Equal(got, []string{"Şifre alanı"}) {
		t.Fatalf("children = %v", got)
	}
	if got := titles("ali", "?q=mob-2"); !slices.Equal(got, []string{"Şifre alanı"}) {
		t.Fatalf("by code = %v", got)
	}
	if got := titles("ali", "?status="+item(base.Statuses, "Bitti").String()); !slices.Equal(got, []string{"Şifre alanı"}) {
		t.Fatalf("by status = %v", got)
	}
	call("ali", "a", get, list(mob)+"?label=x", nil, 400, nil)

	// Two opposite moves at once must not make a circle.
	x, y := create(mob, obj{"title": "X"}), create(mob, obj{"title": "Y"})
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, pair := range [][2]model.TaskDetail{{x, y}, {y, x}} {
		wg.Go(func() {
			codes[i] = send("eda", "a", patch, path(pair[0]), obj{"version": 1, "parent_uuid": pair[1].UUID}).Code
		})
	}
	wg.Wait()
	if slices.Sort(codes); !slices.Equal(codes, []int{200, 400}) {
		t.Fatalf("opposite moves = %v", codes)
	}

	// Many people at once: every task gets a code of its own.
	seen := make([]string, 30)
	for i := range seen {
		wg.Go(func() {
			var env struct{ Data model.TaskDetail }
			_ = json.Unmarshal(send("eda", "a", post, list(mob), obj{"title": "Aynı anda"}).Body.Bytes(), &env)
			seen[i] = env.Data.Code
		})
	}
	wg.Wait()
	slices.Sort(seen)
	if n := len(slices.Compact(slices.Clone(seen))); n != len(seen) || seen[0] == "" {
		t.Fatalf("codes = %v", seen)
	}

	// Dependencies: d1 blocks d2, d2 blocks d3.
	d1, d2, d3 := create(mob, obj{"title": "D1"}), create(mob, obj{"title": "D2"}), create(mob, obj{"title": "D3"})
	link := func(task, other model.TaskDetail) string { return path(task) + "/dependencies/" + other.UUID.String() }
	blocks, blockedBy := obj{"type": "blocks"}, obj{"type": "blocked_by"}
	codesOf := func(links []model.TaskLink) (out []string) {
		for _, l := range links {
			out = append(out, l.Code)
		}
		return out
	}
	var dep model.TaskDetail
	call("eda", "a", put, link(d2, d1), blockedBy, 200, &dep)
	if !slices.Equal(codesOf(dep.BlockedBy), []string{d1.Code}) || dep.OpenBlockers != 1 || len(dep.Blocks) != 0 || dep.Version != 1 {
		t.Fatalf("blocked task = %+v", dep)
	}
	call("eda", "a", put, link(d1, d2), blocks, 200, nil) // the same one again
	call("eda", "a", put, link(d2, d3), blocks, 200, &dep)
	if !slices.Equal(codesOf(dep.BlockedBy), []string{d1.Code}) || !slices.Equal(codesOf(dep.Blocks), []string{d3.Code}) {
		t.Fatalf("task in the middle = %+v", dep)
	}
	// No circles: to itself, back, or through others.
	for i, bad := range []struct {
		path string
		body obj
	}{{link(d1, d1), blocks}, {link(d2, d1), blocks}, {link(d1, d3), blockedBy}, {link(d3, d1), blocks}} {
		if rr := send("eda", "a", put, bad.path, bad.body); rr.Code != 400 || !strings.Contains(rr.Body.String(), `"cycle"`) {
			t.Fatalf("circle %d = %d: %s", i, rr.Code, rr.Body)
		}
	}
	call("eda", "a", put, link(d1, d3), obj{"type": "x"}, 400, nil)
	call("lead", "a", put, link(d1, create(web, obj{"title": "Başka proje"})), blocks, 400, nil)
	call("ali", "a", put, link(d1, d3), blocks, 403, nil)
	call("ali", "a", del, link(d1, d2), nil, 403, nil)
	call("outsider", "a", put, link(d1, d3), blocks, 404, nil)
	call("admin", "b", put, link(d1, d3), blocks, 404, nil)
	call("admin", "b", del, link(d1, d2), nil, 404, nil)

	// A blocked task warns when it goes forward, until its blocker is closed.
	to := func(name string) obj { return obj{"status_uuid": item(base.Statuses, name)} }
	refused := send("eda", "a", patch, path(d2), obj{"version": 1, "status_uuid": item(base.Statuses, "Devam ediyor")})
	if refused.Code != 409 || !strings.Contains(refused.Body.String(), "WORK_TASK_BLOCKED") || !strings.Contains(refused.Body.String(), d1.UUID.String()) || read(d2).Status.Name != "Yapılacak" {
		t.Fatalf("blocked = %d: %s", refused.Code, refused.Body)
	}
	change(d2, obj{"title": "D2 yeni"}, 200)
	change(d2, obj{"status_uuid": item(base.Statuses, "Devam ediyor"), "ignore_blockers": true}, 200)
	change(d2, to("Bitti"), 409)
	change(d2, to("Yapılacak"), 200) // back
	change(d2, to("İptal"), 200)
	change(d2, to("Yapılacak"), 200)
	change(d1, to("Bitti"), 200)
	if got := read(d2); got.OpenBlockers != 0 || len(got.BlockedBy) != 1 {
		t.Fatalf("after the blocker is done = %+v", got)
	}
	change(d2, to("Bitti"), 200)

	// Removing works from either end; doing it again changes nothing.
	call("eda", "a", del, link(d1, d2), nil, 200, &dep)
	if len(dep.Blocks) != 0 {
		t.Fatalf("removed = %+v", dep.Blocks)
	}
	call("eda", "a", del, link(d2, d1), nil, 200, nil)

	// Two opposite dependencies at once must not make a circle.
	for i, l := range []string{link(d1, d2), link(d2, d1)} {
		wg.Go(func() { codes[i] = send("eda", "a", put, l, blocks).Code })
	}
	wg.Wait()
	if slices.Sort(codes); !slices.Equal(codes, []int{200, 400}) {
		t.Fatalf("opposite dependencies = %v", codes)
	}

	// Deleting takes the subtasks along; the codes are not given again.
	last := create(mob, obj{"title": "Silinecek"})
	call("eda", "a", put, link(last, d3), blocks, 200, nil)
	child := create(mob, obj{"title": "Alt", "parent_uuid": last.UUID})
	call("eda", "a", del, path(last), nil, 200, nil)
	call("eda", "a", del, path(last), nil, 404, nil)
	if got := read(d3); !slices.Equal(codesOf(got.BlockedBy), []string{d2.Code}) {
		t.Fatalf("a deleted task still blocks: %+v", got.BlockedBy)
	}
	call("eda", "a", get, path(child), nil, 404, nil)
	call("eda", "a", post, list(mob), obj{"title": "x", "parent_uuid": last.UUID}, 400, nil)
	var before, after int
	_, _ = fmt.Sscanf(child.Code, "MOB-%d", &before)
	next := create(mob, obj{"title": "Sonraki"})
	if _, _ = fmt.Sscanf(next.Code, "MOB-%d", &after); after != before+1 {
		t.Fatalf("code after %s = %s", child.Code, next.Code)
	}

	// With tasks the key stays.
	key := "APP"
	if _, err := projects.Update(ctx, orgs["a"], users["lead"].ID, mob.UUID, model.ProjectInput{Key: &key}); err != model.ErrKeyLocked {
		t.Fatalf("new key: %v", err)
	}

	// Required labels: new tasks need one and the last one stays. Older tasks
	// may still change.
	var p model.ProjectDetail
	call("lead", "a", patch, "/projects/"+mob.UUID.String(), obj{"label_required": true}, 200, &p)
	if !p.LabelRequired || !p.HasTasks {
		t.Fatalf("project = %+v", p)
	}
	call("lead", "a", post, list(mob), obj{"title": "x"}, 400, nil)
	change(a, obj{"title": "Giriş"}, 200)
	hata := item(base.Labels, "Hata")
	change(a, obj{"label_uuids": []uuid.UUID{hata, item(base.Labels, "Tasarım")}}, 200)
	change(a, obj{"label_uuids": []string{}}, 400)
	call("lead", "a", patch, "/projects/"+mob.UUID.String(), obj{"label_required": false}, 200, nil)

	// The project takes its own statuses: tasks follow by name, then category.
	change(a, obj{"status_uuid": item(base.Statuses, "Devam ediyor")}, 200)
	change(b, obj{"status_uuid": item(base.Statuses, "İncelemede")}, 200)
	status := func(name, category string) obj { return obj{"name": name, "color": "#3b82f6", "category": category} }
	own := []obj{status("Sırada", "todo"), status("Kodda", "in_progress"), status("Bitti", "done")}
	out := call("lead", "a", put, mobConfig+"/status", obj{"version": 0, "items": own}, 409, nil)
	if !strings.Contains(out, "WORK_CONFIG_REPLACEMENT_REQUIRED") || !strings.Contains(out, item(base.Statuses, "İncelemede").String()) || !strings.Contains(out, "İncelemede") {
		t.Fatalf("conflict = %s", out)
	}
	if read(b).Status.Name != "İncelemede" || config(mobConfig).Statuses.Source != "organization" {
		t.Fatal("a refused save must change nothing")
	}
	choice := []obj{{"uuid": item(base.Statuses, "İncelemede"), "name": "Kodda"}}
	call("lead", "a", put, mobConfig+"/status", obj{"version": 0, "items": own, "replacements": choice}, 200, nil)
	for task, want := range map[*model.TaskDetail]string{&a: "Kodda", &b: "Kodda", &next: "Sırada"} {
		if got := read(*task).Status.Name; got != want {
			t.Fatalf("%s = %s, want %s", task.Code, got, want)
		}
	}
	// The other project still follows the organization.
	var page struct{ Items []model.Task }
	call("lead", "a", get, list(web), nil, 200, &page)
	if page.Items[0].Status.Name != "Yapılacak" {
		t.Fatalf("other project = %+v", page.Items)
	}
	// Back to what the project inherits.
	call("lead", "a", del, mobConfig+"/status", nil, 200, nil)
	if got := read(b).Status.Name; got != "Devam ediyor" {
		t.Fatalf("after the reset = %s", got)
	}

	// The department's first own set reaches the project, and so does its reset.
	change(b, obj{"status_uuid": item(base.Statuses, "İptal")}, 200)
	call("lead", "a", put, deptConfig+"/status", obj{"version": 0, "items": own}, 409, nil)
	call("lead", "a", put, deptConfig+"/status", obj{"version": 0, "items": append(slices.Clone(own), status("Vazgeçildi", "cancelled"))}, 200, nil)
	if x, y := read(a).Status.Name, read(b).Status.Name; x != "Kodda" || y != "Vazgeçildi" {
		t.Fatalf("department statuses = %s, %s", x, y)
	}
	// So does another owner department.
	sales := departments["Satış"]
	if _, err := projects.Update(ctx, orgs["a"], users["lead"].ID, mob.UUID, model.ProjectInput{OwnerDepartmentUUID: &sales}); err != nil {
		t.Fatal(err)
	}
	if x, y := read(a).Status.Name, read(b).Status.Name; x != "Devam ediyor" || y != "İptal" {
		t.Fatalf("statuses of the new department = %s, %s", x, y)
	}
	call("lead", "a", del, deptConfig+"/status", nil, 200, nil)

	// Labels: by name, or off. Priorities: by name, or the default.
	change(a, obj{"priority_uuid": item(base.Priorities, "Acil")}, 200)
	call("lead", "a", put, mobConfig+"/label", obj{"version": 0, "items": []obj{labelItem("hata"), labelItem("Yeni")}}, 200, nil)
	call("lead", "a", put, mobConfig+"/priority", obj{"version": 0, "items": []obj{{"name": "P1", "color": "#ef4444"}, {"name": "P2", "color": "#ef4444", "is_default": true}}}, 200, nil)
	if got := read(a); len(got.Labels) != 1 || got.Labels[0].Name != "hata" || got.Labels[0].UUID == hata || got.Priority.Name != "P2" {
		t.Fatalf("moved labels and priority = %+v", got)
	}

	// Task writes and set changes at once: nothing is left behind.
	for i := range 8 {
		wg.Go(func() { send("eda", "a", post, list(mob), obj{"title": "Yarış"}) })
		wg.Go(func() {
			if i%2 == 0 {
				send("lead", "a", put, mobConfig+"/status", obj{"version": 0, "items": append(slices.Clone(own), status("Test", "in_review"), status("Vazgeçildi", "cancelled"))})
			} else {
				send("lead", "a", del, mobConfig+"/status", nil)
			}
		})
	}
	wg.Wait()
	count := func(sql string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, orgs["a"]).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM work_tasks t JOIN work_projects p ON p.id = t.project_id JOIN work_config_items i ON i.id = t.status_id
		JOIN work_config_sets s ON s.id = i.set_id WHERE t.organization_id = $1 AND p.key = 'MOB'
		AND COALESCE(s.project_id, 0) <> COALESCE((SELECT c.project_id FROM work_config_sets c WHERE c.project_id = p.id AND c.kind = 'status'), 0)`); n != 0 {
		t.Fatalf("%d tasks use a status of another set", n)
	}

	// Who leaves the organization is no longer the assignee.
	change(b, obj{"assignee_uuid": users["ali"].Uuid}, 200)
	facts := usecase.TaskFacts{Queries: q, Checker: az}
	info, ok, err := facts.Task(ctx, orgs["a"], b.UUID)
	if err != nil || !ok || info.AssigneeUserID == nil || *info.AssigneeUserID != users["ali"].ID || info.ProjectName != "MOB" || info.Status == "" || info.Private {
		t.Fatalf("facts = %+v %v %v", info, ok, err)
	}
	if _, ok, _ := facts.Task(ctx, orgs["b"], b.UUID); ok {
		t.Fatal("facts of another organization")
	}
	for name, want := range map[string]bool{"ali": true, "outsider": false} {
		if ok, err := facts.CanView(ctx, orgs["a"], users[name].ID, b.UUID); err != nil || ok != want {
			t.Fatalf("%s can view = %v, %v", name, ok, err)
		}
	}
	if err := orgSvc.RemoveMember(ctx, orgUUIDs["a"], users["ali"].Uuid); err != nil {
		t.Fatal(err)
	}
	var left model.TaskDetail
	if call("lead", "a", get, path(b), nil, 200, &left); left.Assignee != nil {
		t.Fatalf("assignee = %+v", left.Assignee)
	}

	// Every change is one event and one audit entry; deleting two tasks is two
	// events, and so is every dependency.
	const kinds = "('work.task.created', 'work.task.updated', 'work.task.deleted')"
	ev := count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name IN " + kinds)
	audit := count("SELECT count(*) FROM activity_events WHERE organization_id = $1 AND action LIKE 'work.tasks.%'")
	links := count("SELECT count(*) FROM activity_events WHERE organization_id = $1 AND action LIKE 'work.tasks.dependency_%'")
	if links != 5 || ev != audit+links+1 || count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.task.deleted'") != 2 {
		t.Fatalf("events = %d, audit = %d", ev, audit)
	}

	// TMS-30: the department asks for story points, so nothing is closed without.
	estimation := "/departments/" + sales.String() + "/estimation"
	call("eda", "a", put, estimation, obj{"measure": "story_points"}, 403, nil)
	call("lead", "a", put, estimation, obj{"measure": "hours"}, 400, nil)
	call("lead", "a", put, estimation, obj{"measure": "story_points"}, 200, nil)
	var projectConfig model.Config
	call("lead", "a", get, "/projects/"+mob.UUID.String()+"/config", nil, 200, &projectConfig)
	statuses := projectConfig.Statuses.Items
	k := slices.IndexFunc(statuses, func(it model.ConfigItem) bool { return it.Category != nil && *it.Category == model.CategoryDone })
	done := statuses[k].UUID
	open := create(mob, obj{"title": "estimate me"})
	// ali has left, so read with lead.
	estimate := func(task model.TaskDetail, body obj, want int) (out model.TaskDetail) {
		t.Helper()
		var cur model.TaskDetail
		call("lead", "a", get, path(task), nil, 200, &cur)
		body["version"] = cur.Version
		var dst any
		if want == 200 {
			dst = &out
		}
		call("lead", "a", patch, path(task), body, want, dst)
		return out
	}
	call("lead", "a", post, list(mob), obj{"title": "born done", "status_uuid": done}, 400, nil)
	estimate(open, obj{"status_uuid": done}, 400)
	estimate(open, obj{"story_points": 1000}, 400)
	closed := estimate(open, obj{"status_uuid": done, "story_points": 3}, 200)
	if closed.StoryPoints == nil || *closed.StoryPoints != 3 {
		t.Fatalf("story points = %v", closed.StoryPoints)
	}
	estimate(open, obj{"story_points": nil}, 400)
	var detail model.ProjectDetail
	call("lead", "a", patch, "/projects/"+mob.UUID.String(), obj{"estimation_measure": "none"}, 200, &detail)
	if detail.EffectiveEstimationMeasure != "none" || detail.EstimationMeasure == nil {
		t.Fatalf("own measure = %+v", detail.Project)
	}
	create(mob, obj{"title": "no estimate needed", "status_uuid": done})
	call("lead", "a", patch, "/projects/"+mob.UUID.String(), obj{"estimation_measure": nil}, 200, &detail)
	if detail.EffectiveEstimationMeasure != "story_points" || detail.EstimationMeasure != nil {
		t.Fatalf("inherited measure = %+v", detail.Project)
	}

	// An archived project is read-only.
	if _, _, err := projects.SetArchived(ctx, orgs["a"], users["lead"].ID, mob.UUID, true); err != nil {
		t.Fatal(err)
	}
	call("lead", "a", post, list(mob), obj{"title": "x"}, 409, nil)
	call("lead", "a", del, path(a), nil, 409, nil)
	if call("lead", "a", get, path(a), nil, 200, &left); left.CanEdit {
		t.Fatal("an archived task must be read-only")
	}

	// Module off: 404 on every route.
	enabled[orgs["a"]] = false
	call("lead", "a", get, path(a), nil, 404, nil)
}
