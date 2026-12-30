package work_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
)

// TestPreAnalysis covers CF-293: off by default, the switch of a project, the
// AI rules that stop it and say why, the analysis of a new request, editing,
// rejecting and making it again, who may do what, isolation and audit.
func TestPreAnalysis(t *testing.T) {
	f := newRequestFixture(t)
	checkAudit(t, f.orgs["a"], "work.tasks.created")
	const get, post, put, patch = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch
	type obj = map[string]any

	projects := usecase.NewProjects(f.pool, f.q, f.access, f.access)
	tasks := usecase.NewTasks(projects)
	code := usecase.NewCode(projects, tasks, usecase.NewRequests(projects, f.inbox), &fakeCodeReader{})
	engine := &fakeEngine{}
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.orgs["a"]: true, f.orgs["b"]: true}})
	pre := usecase.NewPreAnalyses(usecase.NewAI(projects, engine), code, svc)
	inbox := map[int64]bool{f.users["owner"].ID: true, f.users["ali"].ID: true, f.users["veli"].ID: true, f.users["disi"].ID: true}
	resolver := codeResolver{orgs: f.orgs, admin: f.users["owner"].ID, inbox: inbox}
	ids := userLoader{}
	for _, u := range f.users {
		ids[u.Uuid] = u.ID
	}
	rec := activity.NewRecorder(f.q, nil)
	work.RegisterCodeRoutes(f.mux, svc, handler.NewCode(code, rec), f.tokens, ids, resolver)
	work.RegisterPreAnalysisRoutes(f.mux, svc, handler.NewPreAnalyses(pre, rec), f.tokens, ids, resolver)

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
	arrive := func(org string, conv uuid.UUID) {
		t.Helper()
		ev, err := events.NewDomain(events.WorkRequestCreated, f.orgs[org], events.WorkPayload{EntityUUID: conv})
		f.must(err)
		f.must(pre.Handle(f.ctx, ev))
	}
	aiRules := func(org string, enabled, customers bool) {
		t.Helper()
		f.exec(`INSERT INTO work_ai_settings (organization_id, enabled, customer_data, providers) VALUES ($1, $2, $3, '{anthropic}')
			ON CONFLICT (organization_id) DO UPDATE SET enabled = EXCLUDED.enabled, customer_data = EXCLUDED.customer_data, providers = EXCLUDED.providers`,
			f.orgs[org], enabled, customers)
	}
	one := f.project("a", "ONE", map[string]string{"owner": authz.Manager, "ali": authz.Editor, "veli": authz.Viewer})
	settings := "projects/" + one.Uuid.String() + "/pre-analysis"
	link := func(subject string) uuid.UUID {
		t.Helper()
		conv := f.conversation("a", f.contact("a", "Ayşe", 0), subject, "")
		f.send(200, f.user("ali"), "a", put, "/v1/work/requests/"+conv.Uuid.String(), obj{"project_uuid": one.Uuid}, nil)
		return conv.Uuid
	}
	aiRules("a", true, true)
	// The fixture's projects are private: AI is off on them until turned on.
	f.exec(`UPDATE work_projects SET ai_enabled = true WHERE id = $1`, one.ID)
	engine.text = `{"summary":"Fatura PDF'i boş geliyor.","module":1,"paths":["internal/modules/billing/pdf","etc/passwd"],"acceptance":["PDF dolu gelir"],"questions":["Hangi fatura?"]}`

	// Off by default: a new request gets nothing and AI is not asked.
	if got := call(200, "veli", "a", get, settings, nil); got["enabled"] != false || got["can_manage"] != false {
		t.Fatalf("defaults = %v", got)
	}
	first := link("Fatura PDF boş")
	arrive("a", first)
	if engine.calls != 0 || f.count(`SELECT count(*) FROM work_pre_analyses WHERE organization_id = $1`, f.orgs["a"]) != 0 {
		t.Fatalf("ran while off: calls %d", engine.calls)
	}
	reqPath := "requests/" + first.String() + "/pre-analysis"
	if got := call(200, "veli", "a", get, reqPath, nil); got["enabled"] != false || got["analysis"] != nil || got["can_edit"] != false {
		t.Fatalf("off = %v", got)
	}
	expect(409, "WORK_PRE_ANALYSIS_DISABLED", "ali", "a", post, reqPath, nil)

	// Managing the project turns it on; the change is audited.
	call(403, "ali", "a", put, settings, obj{"enabled": true})
	call(400, "owner", "a", put, settings, obj{})
	call(404, "owner", "b", put, settings, obj{"enabled": true})
	if got := call(200, "owner", "a", put, settings, obj{"enabled": true}); got["enabled"] != true || got["can_manage"] != true {
		t.Fatalf("settings = %v", got)
	}
	call(200, "owner", "a", put, settings, obj{"enabled": true}) // no change
	if n := f.count(`SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.projects.pre_analysis_set'`, f.orgs["a"]); n != 1 {
		t.Fatalf("audit entries = %d", n)
	}

	// The code map gives the modules the model picks from.
	call(200, "owner", "a", put, "code/settings", obj{"enabled": true})
	billing := call(201, "owner", "a", post, "projects/"+one.Uuid.String()+"/code-modules", obj{"name": "Faturalama", "paths": []string{"internal/modules/billing"}})

	// A request that comes in is analysed; made up folders are dropped.
	second := link("Fatura PDF yine boş")
	arrive("a", second)
	arrive("a", second) // the event again: no second call
	if engine.calls != 1 || !strings.Contains(engine.input.Input, "Faturalama") || !strings.Contains(engine.input.Input, "Fatura PDF yine boş") {
		var status, reason string
		_ = f.pool.QueryRow(f.ctx, `SELECT status, reason FROM work_pre_analyses WHERE organization_id = $1 ORDER BY id DESC LIMIT 1`, f.orgs["a"]).Scan(&status, &reason)
		t.Fatalf("calls %d, input %q, last %s %s", engine.calls, engine.input.Input, status, reason)
	}
	secondPath := "requests/" + second.String() + "/pre-analysis"
	got := call(200, "veli", "a", get, secondPath, nil)
	a := got["analysis"].(obj)
	if got["enabled"] != true || got["can_edit"] != false || a["status"] != "ready" || a["summary"] != "Fatura PDF'i boş geliyor." ||
		a["module"].(obj)["uuid"] != billing["uuid"] || len(a["files"].([]any)) != 1 || a["files"].([]any)[0] != "internal/modules/billing/pdf" ||
		a["questions"].([]any)[0] != "Hangi fatura?" || a["estimate"] != nil || a["reason"] != nil {
		t.Fatalf("analysis = %v", got)
	}
	call(403, "izinsiz", "a", get, secondPath, nil) // no inbox
	call(404, "owner", "b", get, secondPath, nil)   // another organization

	// People edit it; a viewer may not.
	edit := obj{"summary": "Fatura PDF'i boş", "module_uuid": billing["uuid"], "files": []string{"/internal/modules/billing/pdf/", ""}, "acceptance": []string{"PDF dolu"}, "questions": []string{}}
	call(403, "veli", "a", patch, secondPath, edit)
	call(400, "ali", "a", patch, secondPath, obj{"summary": " "})
	call(400, "ali", "a", patch, secondPath, obj{"summary": "x", "files": []string{"../x"}})
	call(400, "ali", "a", patch, secondPath, obj{"summary": "x", "module_uuid": uuid.New()})
	if got := call(200, "ali", "a", patch, secondPath, edit); got["edited"] != true || got["summary"] != "Fatura PDF'i boş" || len(got["files"].([]any)) != 1 || len(got["questions"].([]any)) != 0 {
		t.Fatalf("edited = %v", got)
	}

	// Rejected, it stays rejected until made again.
	if got := call(200, "ali", "a", post, secondPath+"/reject", nil); got["status"] != "rejected" {
		t.Fatalf("rejected = %v", got)
	}
	expect(400, "status", "ali", "a", patch, secondPath, edit)
	if got := call(200, "ali", "a", post, secondPath, nil); got["status"] != "ready" || got["edited"] != false || engine.calls != 2 {
		t.Fatalf("again = %v, calls %d", got, engine.calls)
	}

	// The AI rules stop it, and the reason shows.
	aiRules("a", true, false)
	third := link("Şifre sıfırlama")
	arrive("a", third)
	got = call(200, "ali", "a", get, "requests/"+third.String()+"/pre-analysis", nil)
	if a := got["analysis"].(obj); a["status"] != "failed" || a["reason"] != "WORK_AI_CUSTOMER_DATA_DISABLED" || a["summary"] != "" || engine.calls != 2 {
		t.Fatalf("customer data off = %v", got)
	}
	aiRules("a", false, true)
	if got := call(200, "ali", "a", post, "requests/"+third.String()+"/pre-analysis", nil); got["status"] != "failed" || got["reason"] != "WORK_AI_DISABLED" || engine.calls != 2 {
		t.Fatalf("AI off = %v", got)
	}
	aiRules("a", true, true)
	f.exec(`UPDATE work_projects SET ai_enabled = false WHERE id = $1`, one.ID)
	if got := call(200, "ali", "a", post, "requests/"+third.String()+"/pre-analysis", nil); got["reason"] != "WORK_AI_PROJECT_DISABLED" || engine.calls != 2 {
		t.Fatalf("project AI off = %v", got)
	}
	f.exec(`UPDATE work_projects SET ai_enabled = true WHERE id = $1`, one.ID)
	engine.text = `not json`
	if got := call(200, "ali", "a", post, "requests/"+third.String()+"/pre-analysis", nil); got["reason"] != model.PreAnalysisError {
		t.Fatalf("bad answer = %v", got)
	}

	// The task of a request shows its analysis to who sees both.
	title := "Fatura PDF"
	task, err := tasks.Create(f.ctx, f.orgs["a"], f.users["owner"].ID, one.Uuid, model.TaskInput{Title: &title})
	f.must(err)
	f.send(200, f.user("ali"), "a", put, "/v1/work/requests/"+second.String()+"/tasks/"+task.UUID.String(), nil, nil)
	items := call(200, "veli", "a", get, "tasks/"+task.UUID.String()+"/pre-analyses", nil)["items"].([]any)
	if len(items) != 1 || items[0].(obj)["analysis"].(obj)["status"] != "ready" || items[0].(obj)["request"].(obj)["uuid"] != second.String() {
		t.Fatalf("task analyses = %v", items)
	}
	call(403, "izinsiz", "a", get, "tasks/"+task.UUID.String()+"/pre-analyses", nil)

	// Turned off, nothing new runs; what is there stays.
	call(200, "owner", "a", put, settings, obj{"enabled": false})
	fourth := link("Yeni talep")
	arrive("a", fourth)
	if got := call(200, "ali", "a", get, "requests/"+fourth.String()+"/pre-analysis", nil); got["analysis"] != nil || got["enabled"] != false {
		t.Fatalf("off again = %v", got)
	}
	if got := call(200, "ali", "a", get, secondPath, nil); got["analysis"] == nil {
		t.Fatalf("kept = %v", got)
	}
	checkAudit(t, f.orgs["a"], "work.tasks.created")
}
