package work_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/codemap"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
)

// fakeCodeReader serves a repository from memory.
type fakeCodeReader struct {
	snap  codemap.Snapshot
	err   error
	reads []string
}

func (f *fakeCodeReader) Read(_ context.Context, repository, branch string) (codemap.Snapshot, error) {
	f.reads = append(f.reads, repository+"@"+branch)
	return f.snap, f.err
}

// codeResolver gives owner tenant.work.admin and the inbox; izinsiz has no
// inbox.
type codeResolver struct {
	orgs  map[string]int64
	admin int64
	inbox map[int64]bool
}

func (s codeResolver) Resolve(_ context.Context, ref string, userID int64) (orgctx.Scope, error) {
	id, ok := s.orgs[ref]
	if !ok {
		return orgctx.Scope{}, orgctx.ErrNotMember
	}
	perms := []string{rbac.PermTenantWorkAccess}
	if s.inbox[userID] {
		perms = append(perms, rbac.PermTenantConversationsRead, rbac.PermTenantConversationsManage)
	}
	if userID == s.admin {
		perms = append(perms, rbac.PermTenantWorkAdmin, rbac.PermTenantConversationsReadAll)
	}
	return orgctx.Scope{ID: id, UUID: uuid.New(), Slug: ref, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember, Permissions: perms}, nil
}

// TestCodeMap covers CF-292 over HTTP: the switch that keeps it off, linking a
// repository, extraction and what it keeps, modules by hand, the module of a
// task and of a request, access, isolation and audit.
func TestCodeMap(t *testing.T) {
	f := newRequestFixture(t)
	checkAudit(t, f.orgs["a"], "work.tasks.created")
	const get, post, put, patch, del = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete
	type obj = map[string]any

	reader := &fakeCodeReader{snap: codemap.Snapshot{
		Branch: "main", Commit: "c1",
		Files:      []string{"internal/modules/billing/a.go", "internal/modules/billing/b.go", "internal/modules/auth/c.go", "README.md"},
		Codeowners: "/internal/modules/billing/ @acme/billing\n",
	}}
	projects := usecase.NewProjects(f.pool, f.q, f.access, f.access)
	tasks := usecase.NewTasks(projects)
	code := usecase.NewCode(projects, tasks, usecase.NewRequests(projects, f.inbox), reader)
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.orgs["a"]: true, f.orgs["b"]: true}})
	inbox := map[int64]bool{f.users["owner"].ID: true, f.users["ali"].ID: true, f.users["veli"].ID: true, f.users["disi"].ID: true}
	resolver := codeResolver{orgs: f.orgs, admin: f.users["owner"].ID, inbox: inbox}
	ids := userLoader{}
	for _, u := range f.users {
		ids[u.Uuid] = u.ID
	}
	work.RegisterCodeRoutes(f.mux, svc, handler.NewCode(code, activity.NewRecorder(f.q, nil)), f.tokens, ids, resolver)

	call := func(want int, as, org, method, path string, in any) obj {
		t.Helper()
		var out obj
		f.send(want, f.user(as), org, method, "/v1/work/"+path, in, &out)
		return out
	}
	expect := func(want int, errCode, as, org, method, path string, in any) {
		t.Helper()
		if body := f.send(want, f.user(as), org, method, "/v1/work/"+path, in, nil); !strings.Contains(body, errCode) {
			t.Errorf("%s %s = %s, want %s", method, path, body, errCode)
		}
	}
	one := f.project("a", "ONE", map[string]string{"owner": authz.Manager, "ali": authz.Editor, "veli": authz.Viewer})
	foreign := f.project("b", "FOR", map[string]string{"owner": authz.Manager})
	mapOf := "projects/" + one.Uuid.String() + "/code-map"

	// Off by default: nothing of it answers, and nothing is read.
	if got := call(200, "ali", "a", get, "code/settings", nil); got["enabled"] != false || got["can_manage"] != false {
		t.Fatalf("defaults = %v", got)
	}
	expect(404, "WORK_CODE_MAP_DISABLED", "owner", "a", get, mapOf, nil)
	expect(404, "WORK_CODE_MAP_DISABLED", "owner", "a", put, mapOf+"/repository", obj{"repository": "acme/shop"})
	expect(404, "WORK_CODE_MAP_DISABLED", "owner", "a", post, mapOf+"/extract", nil)
	if len(reader.reads) != 0 {
		t.Fatalf("read while off: %v", reader.reads)
	}

	// Only tenant.work.admin turns it on.
	call(403, "ali", "a", put, "code/settings", obj{"enabled": true})
	call(400, "owner", "a", put, "code/settings", obj{})
	if got := call(200, "owner", "a", put, "code/settings", obj{"enabled": true}); got["enabled"] != true || got["can_manage"] != true {
		t.Fatalf("settings = %v", got)
	}
	call(200, "owner", "a", put, "code/settings", obj{"enabled": true}) // no change
	// The other organization keeps it off.
	expect(404, "WORK_CODE_MAP_DISABLED", "owner", "b", get, "projects/"+foreign.Uuid.String()+"/code-map", nil)

	// Seeing the project is enough to read; managing it to change.
	if got := call(200, "veli", "a", get, mapOf, nil); got["repository"] != nil || len(got["modules"].([]any)) != 0 || got["can_manage"] != false {
		t.Fatalf("empty map = %v", got)
	}
	call(404, "izinsiz", "a", get, mapOf, nil)
	call(404, "owner", "b", get, mapOf, nil) // another organization's project
	call(403, "ali", "a", put, mapOf+"/repository", obj{"repository": "acme/shop"})
	call(400, "owner", "a", put, mapOf+"/repository", obj{"repository": "not a repository"})
	call(400, "owner", "a", put, mapOf+"/repository", obj{"repository": "acme/shop", "branch": "a..b"})
	expect(404, "NOT_FOUND", "owner", "a", post, mapOf+"/extract", nil) // no repository yet
	if got := call(200, "owner", "a", put, mapOf+"/repository", obj{"repository": "https://github.com/acme/shop"}); got["repository"] != "acme/shop" || got["branch"] != "" || got["extracted_at"] != nil {
		t.Fatalf("linked = %v", got)
	}

	// Extraction makes modules of the folders, with their CODEOWNERS.
	call(403, "ali", "a", post, mapOf+"/extract", nil)
	got := call(200, "owner", "a", post, mapOf+"/extract", nil)
	if got["added"] != float64(2) || got["removed"] != float64(0) || got["repository"].(obj)["commit"] != "c1" || got["can_manage"] != true {
		t.Fatalf("extraction = %v", got)
	}
	if !slices.Equal(reader.reads, []string{"acme/shop@"}) {
		t.Fatalf("reads = %v", reader.reads)
	}
	modules := func(as string) map[string]obj {
		t.Helper()
		out := map[string]obj{}
		for _, m := range call(200, as, "a", get, mapOf, nil)["modules"].([]any) {
			out[m.(obj)["name"].(string)] = m.(obj)
		}
		return out
	}
	byName := modules("veli")
	billing, auth := byName["billing"], byName["auth"]
	if billing == nil || auth == nil || billing["source"] != "extracted" || billing["owners"].([]any)[0] != "@acme/billing" || billing["paths"].([]any)[0] != "internal/modules/billing" {
		t.Fatalf("modules = %v", byName)
	}

	// People edit an extracted module and add their own.
	call(403, "ali", "a", patch, "code-modules/"+billing["uuid"].(string), obj{"name": "Faturalama"})
	call(404, "owner", "b", patch, "code-modules/"+billing["uuid"].(string), obj{"name": "Faturalama"})
	edited := call(200, "owner", "a", patch, "code-modules/"+billing["uuid"].(string), obj{
		"name": "Faturalama", "description": "Ödeme ve fatura", "paths": []string{"/internal/modules/billing/", "internal/modules/billing"}, "owners": []string{"@acme/billing"},
	})
	if edited["edited"] != true || len(edited["paths"].([]any)) != 1 {
		t.Fatalf("edited = %v", edited)
	}
	call(400, "owner", "a", post, "projects/"+one.Uuid.String()+"/code-modules", obj{"name": " "})
	call(400, "owner", "a", post, "projects/"+one.Uuid.String()+"/code-modules", obj{"name": "x", "paths": []string{"../etc"}})
	call(403, "ali", "a", post, "projects/"+one.Uuid.String()+"/code-modules", obj{"name": "Mobil"})
	mobile := call(201, "owner", "a", post, "projects/"+one.Uuid.String()+"/code-modules", obj{"name": "Mobil", "paths": []string{"mobile"}})
	if mobile["source"] != "manual" {
		t.Fatalf("manual = %v", mobile)
	}
	expect(409, "taken", "owner", "a", post, "projects/"+one.Uuid.String()+"/code-modules", obj{"name": "mobil"})

	// Extracting again follows the repository but keeps what people made.
	reader.snap = codemap.Snapshot{Branch: "main", Commit: "c2", Files: []string{"internal/modules/billing/a.go", "internal/modules/search/s.go"}}
	got = call(200, "owner", "a", post, mapOf+"/extract", nil)
	if got["added"] != float64(1) || got["removed"] != float64(1) || got["kept"] != float64(1) || got["updated"] != float64(0) {
		t.Fatalf("second extraction = %v", got)
	}
	byName = modules("owner")
	if _, ok := byName["auth"]; ok || byName["search"] == nil || byName["Faturalama"]["description"] != "Ödeme ve fatura" || byName["Mobil"] == nil {
		t.Fatalf("after extraction = %v", byName)
	}

	// The App not installed on the repository is said plainly.
	reader.err = model.ErrCodeAppNotInstalled
	expect(422, "WORK_CODE_APP_NOT_INSTALLED", "owner", "a", post, mapOf+"/extract", nil)
	reader.err = model.ErrCodeRepositoryUnreadable
	expect(422, "WORK_CODE_REPOSITORY_UNREADABLE", "owner", "a", post, mapOf+"/extract", nil)
	reader.err = nil

	// A task is filed under a module of its project by who edits the task.
	title := "Fatura PDF'i boş"
	task, err := tasks.Create(f.ctx, f.orgs["a"], f.users["owner"].ID, one.Uuid, model.TaskInput{Title: &title})
	f.must(err)
	taskPath := "tasks/" + task.UUID.String() + "/code-module"
	if got := call(200, "veli", "a", get, taskPath, nil); got["module"] != nil || got["can_change"] != false {
		t.Fatalf("task module = %v", got)
	}
	call(403, "veli", "a", put, taskPath, obj{"module_uuid": mobile["uuid"]})
	call(404, "izinsiz", "a", get, taskPath, nil)
	other := call(201, "owner", "a", post, "projects/"+one.Uuid.String()+"/code-modules", obj{"name": "Geçici"})
	call(400, "ali", "a", put, taskPath, obj{"module_uuid": uuid.New()})
	if got := call(200, "ali", "a", put, taskPath, obj{"module_uuid": mobile["uuid"]}); got["module"].(obj)["name"] != "Mobil" {
		t.Fatalf("set = %v", got)
	}
	if got := call(200, "veli", "a", get, taskPath, nil); got["module"].(obj)["uuid"] != mobile["uuid"] {
		t.Fatalf("task module = %v", got)
	}

	// A request too, by who edits the project and sees the conversation.
	conv := f.conversation("a", f.contact("a", "Ayşe", 0), "Fatura gelmedi", "")
	f.send(200, f.user("ali"), "a", put, "/v1/work/requests/"+conv.Uuid.String(), obj{"project_uuid": one.Uuid}, nil)
	reqPath := "requests/" + conv.Uuid.String() + "/code-module"
	if got := call(200, "veli", "a", get, reqPath, nil); got["module"] != nil || got["can_change"] != false {
		t.Fatalf("request module = %v", got)
	}
	call(403, "izinsiz", "a", get, reqPath, nil) // no inbox
	call(403, "veli", "a", put, reqPath, obj{"module_uuid": mobile["uuid"]})
	call(200, "ali", "a", put, reqPath, obj{"module_uuid": other["uuid"]})
	if got := call(200, "ali", "a", get, reqPath, nil); got["module"].(obj)["name"] != "Geçici" || got["can_change"] != true {
		t.Fatalf("request module = %v", got)
	}
	unlinked := f.conversation("a", f.contact("a", "Can", 0), "Proje yok", "")
	call(404, "owner", "a", get, "requests/"+unlinked.Uuid.String()+"/code-module", nil)

	// Deleting a module takes it off what was filed under it.
	call(200, "owner", "a", del, "code-modules/"+other["uuid"].(string), nil)
	call(404, "owner", "a", del, "code-modules/"+other["uuid"].(string), nil)
	if got := call(200, "ali", "a", get, reqPath, nil); got["module"] != nil {
		t.Fatalf("after delete = %v", got)
	}
	call(200, "ali", "a", put, taskPath, obj{"module_uuid": nil})
	if got := call(200, "ali", "a", get, taskPath, nil); got["module"] != nil {
		t.Fatalf("cleared = %v", got)
	}

	// Unlinking keeps the modules.
	call(403, "ali", "a", del, mapOf+"/repository", nil)
	call(200, "owner", "a", del, mapOf+"/repository", nil)
	call(404, "owner", "a", del, mapOf+"/repository", nil)
	if got := call(200, "owner", "a", get, mapOf, nil); got["repository"] != nil || len(got["modules"].([]any)) != 3 {
		t.Fatalf("after unlink = %v", got)
	}

	// Off again, it is gone; the map waits for it to come back.
	call(200, "owner", "a", put, "code/settings", obj{"enabled": false})
	expect(404, "WORK_CODE_MAP_DISABLED", "veli", "a", get, mapOf, nil)
	expect(404, "WORK_CODE_MAP_DISABLED", "veli", "a", get, taskPath, nil)
	expect(404, "WORK_CODE_MAP_DISABLED", "ali", "a", get, reqPath, nil)
	if n := f.count("SELECT count(*) FROM work_code_modules WHERE organization_id = $1", f.orgs["a"]); n != 3 {
		t.Fatalf("modules kept = %d", n)
	}
}
