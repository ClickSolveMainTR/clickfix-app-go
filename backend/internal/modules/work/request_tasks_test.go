package work_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
)

// TestRequestTasks covers TMS-51: opening and linking tasks, the progress a
// request shows, where tasks are opened, who sees what, merging, isolation,
// events and audit.
func TestRequestTasks(t *testing.T) {
	f := newRequestFixture(t)
	org := f.orgs["a"]
	checkAudit(t, org)
	const get, post, put, del = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete
	type obj = map[string]any
	support := f.project("a", "SUP", map[string]string{"owner": authz.Manager, "ali": authz.Editor, "veli": authz.Viewer})
	dev := f.project("a", "DEV", map[string]string{"owner": authz.Manager, "ali": authz.Editor, "disi": authz.Viewer})
	secret := f.project("a", "SEC", map[string]string{"owner": authz.Manager})
	foreign := f.project("b", "FOR", map[string]string{"owner": authz.Manager, "ali": authz.Editor})
	code := func(want int, code, as, method, path string, in any) {
		t.Helper()
		if body := f.send(want, f.user(as), "a", method, "/v1/work/"+path, in, nil); !strings.Contains(body, code) {
			t.Errorf("%s %s = %s, want %s", method, path, body, code)
		}
	}
	at := func(c db.Conversation) string { return "requests/" + c.Uuid.String() }
	tasks := func(as string, c db.Conversation) (out model.RequestTasks) {
		t.Helper()
		f.send(200, f.user(as), "a", get, "/v1/work/"+at(c)+"/tasks", nil, &out)
		return out
	}
	open := func(as string, c db.Conversation, p db.WorkProject, title string) (out model.TaskDetail) {
		t.Helper()
		f.send(201, f.user(as), "a", post, "/v1/work/"+at(c)+"/tasks", obj{"project_uuid": p.Uuid, "title": title}, &out)
		return out
	}
	link := func(as, method string, c db.Conversation, task uuid.UUID) (out model.RequestTasks) {
		t.Helper()
		f.send(200, f.user(as), "a", method, "/v1/work/"+at(c)+"/tasks/"+task.String(), nil, &out)
		return out
	}
	titles := func(in model.RequestTasks) string {
		out := []string{}
		for _, it := range in.Items {
			out = append(out, it.Code)
		}
		return strings.Join(out, " ")
	}
	events := func(name string, id uuid.UUID, field string) int {
		t.Helper()
		return f.count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = $2 AND payload::text LIKE '%' || $3 || '%' AND payload::text LIKE '%\"' || $4 || '\"%'", org, name, id.String(), field)
	}
	// finish puts the task into the first status of the category.
	finish := func(task uuid.UUID, category string) {
		t.Helper()
		f.exec(`UPDATE work_tasks t SET status_id = (SELECT i.id FROM work_config_items i JOIN work_config_sets s ON s.id = i.set_id
			WHERE s.organization_id = t.organization_id AND s.kind = 'status' AND s.project_id IS NULL AND s.department_id IS NULL AND i.category = $2 ORDER BY i.sort_order LIMIT 1)
			WHERE t.uuid = $1`, task, category)
	}
	var config model.Config
	f.send(200, f.user("owner"), "a", get, "/v1/work/projects/"+support.Uuid.String()+"/config", nil, &config)
	bug := config.RequestCategories.Items[1]

	ayse := f.contact("a", "Ayşe", 0)
	login, bill := f.conversation("a", ayse, "Giriş", ""), f.conversation("a", ayse, "Fatura", "owner")
	plain := f.conversation("a", ayse, "Bağsız", "")
	foreignConv := f.conversation("b", f.contact("b", "Yabancı", 0), "Başka", "")
	for _, c := range []db.Conversation{login, bill} {
		f.send(200, f.user("owner"), "a", put, "/v1/work/"+at(c), obj{"project_uuid": support.Uuid, "category_uuid": bug.UUID}, nil)
	}

	// Opening one needs the request and the project of the task.
	body := obj{"project_uuid": dev.Uuid, "title": "x"}
	code(403, "", "veli", post, at(login)+"/tasks", body)
	code(403, "", "izinsiz", post, at(login)+"/tasks", body)
	code(404, "", "disi", post, at(login)+"/tasks", body)
	code(404, "", "ali", post, at(bill)+"/tasks", body) // somebody else's conversation
	code(404, "", "ali", post, at(plain)+"/tasks", body)
	code(404, "", "ali", post, at(foreignConv)+"/tasks", body)
	code(404, "", "ali", post, at(login)+"/tasks", obj{"project_uuid": secret.Uuid, "title": "x"})
	code(404, "", "ali", post, at(login)+"/tasks", obj{"project_uuid": foreign.Uuid, "title": "x"})
	code(400, "title", "ali", post, at(login)+"/tasks", obj{"project_uuid": dev.Uuid})
	if n := f.count("SELECT count(*) FROM work_tasks WHERE organization_id = $1", org); n != 0 {
		t.Fatalf("a refused request opened %d tasks", n)
	}
	first := open("ali", login, dev, "Giriş ekranını düzelt")
	if first.Code != "DEV-1" || first.Project.UUID != dev.Uuid {
		t.Errorf("task = %+v", first)
	}
	if events("work.request.updated", login.Uuid, "tasks") != 1 || events("work.task.created", first.UUID, "entity_uuid") != 1 {
		t.Error("no events for a task of a request")
	}
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.requests.task_opened' AND resource_uuid = $2 AND payload->>'task_uuid' = $3", org, login.Uuid, first.UUID.String()); n != 1 {
		t.Errorf("audit records = %d, want 1", n)
	}

	// Several tasks per request and several requests per task. Seeing a task is
	// enough to link it.
	hidden := open("owner", login, secret, "Sızıntı")
	link("owner", put, bill, first.UUID)
	link("owner", put, bill, first.UUID) // there already
	if n := events("work.task.updated", first.UUID, "requests"); n != 1 {
		t.Errorf("events of a link = %d, want 1", n)
	}
	code(404, "", "ali", put, at(login)+"/tasks/"+hidden.UUID.String(), nil)
	code(404, "", "ali", del, at(login)+"/tasks/"+hidden.UUID.String(), nil)
	code(403, "", "veli", put, at(login)+"/tasks/"+first.UUID.String(), nil)
	if got := tasks("owner", login); titles(got) != "DEV-1 SEC-1" || got.Progress != (model.TaskProgress{Total: 2}) {
		t.Errorf("tasks = %+v", got)
	}

	// Tasks the caller does not see count, but are not named.
	if got := tasks("ali", login); titles(got) != "DEV-1" || got.Progress.Total != 2 {
		t.Errorf("tasks of ali = %+v", got)
	}
	if got := tasks("veli", login); titles(got) != "" || got.Progress.Total != 2 || got.Target != nil {
		t.Errorf("tasks of a viewer = %+v", got)
	}
	if raw := f.send(200, f.user("ali"), "a", get, "/v1/work/"+at(login)+"/tasks", nil, nil); strings.Contains(raw, "Sızıntı") || strings.Contains(raw, "SEC") {
		t.Errorf("a hidden task is named: %s", raw)
	}
	code(404, "", "disi", get, at(login)+"/tasks", nil)
	code(403, "", "izinsiz", get, at(login)+"/tasks", nil)
	f.send(404, f.user("ali"), "b", get, "/v1/work/"+at(login)+"/tasks", nil, nil)

	// The request shows when its tasks are finished, and stays open.
	progress := func(c db.Conversation) model.TaskProgress {
		t.Helper()
		var page struct{ Items []model.Request }
		f.send(200, f.user("owner"), "a", get, "/v1/work/projects/"+support.Uuid.String()+"/requests", nil, &page)
		i := slices.IndexFunc(page.Items, func(r model.Request) bool { return r.UUID == c.Uuid })
		if i < 0 {
			t.Fatal("the request is gone")
		}
		if page.Items[i].ConversationStatus != "open" {
			t.Errorf("the tasks changed the request: %+v", page.Items[i])
		}
		return page.Items[i].Tasks
	}
	finish(first.UUID, model.CategoryDone)
	finish(hidden.UUID, model.CategoryCancelled)
	want := model.TaskProgress{Total: 2, Done: 1, Cancelled: 1}
	if got := progress(login); got != want {
		t.Errorf("progress = %+v", got)
	}
	if got := tasks("ali", login); got.Progress != want || *got.Items[0].Status.Category != model.CategoryDone {
		t.Errorf("tasks = %+v", got)
	}

	// The task shows its requests to who sees them.
	of := func(as string, task uuid.UUID) (out model.TaskRequests) {
		t.Helper()
		f.send(200, f.user(as), "a", get, "/v1/work/tasks/"+task.String()+"/requests", nil, &out)
		return out
	}
	if got := of("owner", first.UUID); len(got.Items) != 2 || got.Hidden != 0 || got.Items[0].Subject != "Giriş" || got.Items[0].Project.UUID != support.Uuid {
		t.Errorf("requests = %+v", got)
	}
	if got := of("ali", first.UUID); len(got.Items) != 1 || got.Items[0].UUID != login.Uuid || got.Hidden != 1 {
		t.Errorf("requests of ali = %+v", got)
	}
	if got := of("disi", first.UUID); len(got.Items) != 0 || got.Hidden != 2 { // sees the conversations, not their project
		t.Errorf("requests of disi = %+v", got)
	}
	code(404, "", "veli", get, "tasks/"+first.UUID.String()+"/requests", nil)
	code(403, "", "izinsiz", get, "tasks/"+first.UUID.String()+"/requests", nil)

	// Where the next task is opened: category, department, own project.
	target := func(as string, by string, p *db.WorkProject) {
		t.Helper()
		got := tasks(as, login).Target
		if got == nil || got.By != by || (got.Project == nil) != (p == nil) || p != nil && got.Project.UUID != p.Uuid {
			t.Errorf("target of %s = %+v, want %s", as, got, by)
		}
	}
	rules := "projects/" + support.Uuid.String() + "/request-targets"
	set := func(as string, in obj) (out struct{ Items []model.RequestRule }) {
		t.Helper()
		f.send(200, f.user(as), "a", put, "/v1/work/"+rules, in, &out)
		return out
	}
	target("ali", model.TargetByRequest, &support)
	var department uuid.UUID
	f.must(f.pool.QueryRow(f.ctx, "SELECT uuid FROM departments WHERE id = $1", dev.OwnerDepartmentID).Scan(&department))
	f.exec("UPDATE conversations SET department_id = $2 WHERE id = $1", login.ID, dev.OwnerDepartmentID)
	byDepartment := func(p any) obj { return obj{"department_uuid": department, "project_uuid": p} }
	byCategory := func(p any) obj { return obj{"category_uuid": bug.UUID, "project_uuid": p} }
	code(403, "", "ali", put, rules, byDepartment(dev.Uuid))
	code(404, "", "disi", put, rules, byDepartment(dev.Uuid))
	code(400, "project_uuid", "owner", put, rules, byDepartment(foreign.Uuid))
	code(400, "category_uuid", "owner", put, rules, obj{"project_uuid": dev.Uuid})
	code(400, "category_uuid", "owner", put, rules, obj{"category_uuid": uuid.New(), "project_uuid": dev.Uuid})
	code(400, "department_uuid", "owner", put, rules, obj{"department_uuid": uuid.New(), "project_uuid": dev.Uuid})
	set("owner", byDepartment(dev.Uuid))
	target("ali", model.TargetByDepartment, &dev)
	if got := set("owner", byCategory(secret.Uuid)); len(got.Items) != 2 || got.Items[0].Category.UUID != bug.UUID || got.Items[0].Project.UUID != secret.Uuid || got.Items[1].Department.UUID != department {
		t.Errorf("rules = %+v", got)
	}
	target("owner", model.TargetByCategory, &secret)
	target("ali", model.TargetByCategory, nil) // not named
	if raw := f.send(200, f.user("ali"), "a", get, "/v1/work/"+rules, nil, nil); strings.Contains(raw, "SEC") || strings.Contains(raw, secret.Uuid.String()) {
		t.Errorf("a rule names a hidden project: %s", raw)
	}
	code(404, "", "disi", get, rules, nil)
	f.send(200, f.user("izinsiz"), "a", get, "/v1/work/projects/"+f.project("a", "NOI", map[string]string{"izinsiz": authz.Viewer}).Uuid.String()+"/request-targets", nil, nil)
	f.exec("UPDATE work_projects SET archived_at = now() WHERE id = $1", secret.ID)
	target("owner", model.TargetByDepartment, &dev)
	code(400, "archived", "owner", put, rules, byCategory(secret.Uuid))
	f.exec("UPDATE work_projects SET archived_at = NULL WHERE id = $1", secret.ID)

	// A list of its own keeps the rules of the categories with the same name.
	items := []obj{{"name": strings.ToUpper(bug.Name[:1]) + bug.Name[1:], "color": bug.Color}, {"name": "Yeni", "color": "#112233"}}
	configPath := "/v1/work/projects/" + support.Uuid.String() + "/config/request_category"
	f.send(200, f.user("owner"), "a", put, configPath, obj{"version": 0, "items": items}, &config)
	target("owner", model.TargetByCategory, &secret)
	// One takes over the name of another that goes: only one rule is left.
	own := config.RequestCategories
	set("owner", obj{"category_uuid": own.Items[1].UUID, "project_uuid": dev.Uuid})
	f.send(200, f.user("owner"), "a", put, configPath, obj{"version": own.Version, "items": []obj{{"uuid": own.Items[1].UUID, "name": bug.Name, "color": "#112233"}}}, nil)
	target("owner", model.TargetByCategory, &dev)
	set("owner", byDepartment(nil))
	set("owner", byDepartment(nil)) // gone already
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.projects.request_target_set'", org); n != 4 {
		t.Errorf("audit records of rules = %d, want 4", n)
	}

	// Unlinking keeps the task; a deleted task is on no request.
	if got := link("ali", del, login, first.UUID); titles(got) != "" || got.Progress.Total != 1 {
		t.Errorf("after unlinking = %+v", got)
	}
	link("ali", del, login, first.UUID) // gone already
	second := open("owner", login, support, "İkinci")
	f.exec("UPDATE work_tasks SET deleted_at = now() WHERE uuid = $1", second.UUID)
	if got := progress(login); got.Total != 1 {
		t.Errorf("a deleted task counts: %+v", got)
	}
	code(404, "", "owner", put, at(login)+"/tasks/"+second.UUID.String(), nil)

	// A merge brings the tasks along, once each.
	link("owner", put, login, first.UUID)
	_, err := f.inbox.Merge(f.ctx, org, convusecase.Actor{ID: f.users["owner"].ID, UUID: f.users["owner"].Uuid}, bill.Uuid, login.Uuid)
	f.must(err)
	if got := tasks("owner", bill); titles(got) != "DEV-1 SEC-1" && titles(got) != "SEC-1 DEV-1" {
		t.Errorf("after the merge = %+v", got)
	}
	code(404, "", "owner", post, at(login)+"/tasks", body)

	// Moving keeps them, an archived project changes nothing, and leaving the
	// project ends the links.
	f.send(200, f.user("owner"), "a", put, "/v1/work/"+at(bill), obj{"project_uuid": dev.Uuid}, nil)
	if got := tasks("owner", bill); got.Progress.Total != 2 {
		t.Errorf("after moving = %+v", got)
	}
	f.exec("UPDATE work_projects SET archived_at = now() WHERE id = $1", dev.ID)
	if got := tasks("owner", bill); got.Target != nil {
		t.Errorf("target in an archived project = %+v", got)
	}
	code(409, "PROJECT_ARCHIVED", "owner", post, at(bill)+"/tasks", obj{"project_uuid": support.Uuid, "title": "x"})
	code(409, "PROJECT_ARCHIVED", "owner", del, at(bill)+"/tasks/"+first.UUID.String(), nil)
	f.exec("UPDATE work_projects SET archived_at = NULL WHERE id = $1", dev.ID)
	f.send(200, f.user("owner"), "a", del, "/v1/work/"+at(bill), nil, nil)
	if n := f.count("SELECT count(*) FROM work_request_tasks WHERE organization_id = $1", org); n != 0 {
		t.Errorf("links = %d, want 0", n)
	}
	if got := of("owner", first.UUID); len(got.Items) != 0 || got.Hidden != 0 {
		t.Errorf("requests = %+v", got)
	}
}
