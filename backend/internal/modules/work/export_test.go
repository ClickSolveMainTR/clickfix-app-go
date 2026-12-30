package work_test

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/xuri/excelize/v2"
)

// TestExport covers TMS-80 over HTTP: the file holds only what the caller sees
// on the screen, and every export is in the audit log.
func TestExport(t *testing.T) {
	f := newRequestFixture(t)
	projects := usecase.NewProjects(f.pool, f.q, f.access, f.access)
	tasks, reports := usecase.NewTasks(projects), usecase.NewReports(projects)
	rec := activity.NewRecorder(f.q, nil)
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.orgs["a"]: true, f.orgs["b"]: true}})
	resolver := requestResolver{orgs: f.orgs, perms: map[int64][]string{}}
	for name, u := range f.users {
		resolver.perms[u.ID] = []string{"tenant.work.access"}
		if name != "izinsiz" {
			resolver.perms[u.ID] = append(resolver.perms[u.ID], "tenant.conversations.read")
		}
	}
	work.RegisterTaskRoutes(f.mux, svc, handler.NewTasks(tasks, rec), f.tokens, userIDsOf(f), resolver)
	work.RegisterReportRoutes(f.mux, svc, handler.NewReports(reports), f.tokens, userIDsOf(f), resolver)

	one := f.project("a", "ONE", map[string]string{"owner": authz.Manager, "veli": authz.Viewer, "izinsiz": authz.Viewer})
	two := f.project("a", "TWO", map[string]string{"owner": authz.Manager})
	owner, veli := f.users["owner"].ID, f.users["veli"].ID

	task := func(project model.ProjectRef, title string, assignee int64) {
		t.Helper()
		out, err := tasks.Create(f.ctx, f.orgs["a"], owner, project.UUID, model.TaskInput{Title: &title})
		f.must(err)
		f.exec("UPDATE work_tasks SET assignee_user_id = NULLIF($1::bigint, 0) WHERE uuid = $2", assignee, out.UUID)
	}
	const formula = `=HYPERLINK("http://example.test")`
	task(model.ProjectRef{UUID: one.Uuid}, formula, veli)
	task(model.ProjectRef{UUID: one.Uuid}, "Şifre ekranı", owner)
	task(model.ProjectRef{UUID: two.Uuid}, "Gizli iş", owner)

	contact := f.contact("a", "Ayşe", 0)
	for subject, assignee := range map[string]string{"Herkesin talebi": "", "Sahibin talebi": "owner"} {
		conv := f.conversation("a", contact, subject, assignee)
		f.exec("INSERT INTO work_requests (organization_id, conversation_id, project_id) VALUES ($1, $2, $3)", f.orgs["a"], conv.ID, one.ID)
	}
	_, err := reports.Refresh(f.ctx)
	f.must(err)
	var department string
	f.must(f.pool.QueryRow(f.ctx, "SELECT uuid FROM departments WHERE id = $1", two.OwnerDepartmentID).Scan(&department))

	exports := func() int {
		return f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action LIKE 'work.%.exported'", f.orgs["a"])
	}
	// download expects a file and one more record; refused expects neither.
	download := func(as, path string) [][]string {
		t.Helper()
		before := exports()
		body := f.send(200, f.user(as), "a", http.MethodGet, "/v1/work/"+path, nil, nil)
		if got := exports(); got != before+1 {
			t.Errorf("%s %s: %d audit records, want %d", as, path, got, before+1)
		}
		rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\uFEFF"))).ReadAll()
		f.must(err)
		return rows[1:]
	}
	refused := func(want int, as, org, path string) {
		t.Helper()
		before := exports()
		f.send(want, f.user(as), org, http.MethodGet, "/v1/work/"+path, nil, nil)
		if got := exports(); got != before {
			t.Errorf("%s %s: a refused export was recorded", as, path)
		}
	}
	column := func(rows [][]string, i int) []string {
		out := []string{}
		for _, r := range rows {
			out = append(out, r[i])
		}
		slices.Sort(out)
		return out
	}
	expect := func(what string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", what, got, want)
		}
	}
	base := "projects/" + one.Uuid.String()

	expect("veli projects", column(download("veli", "projects/export?format=csv"), 0), "ONE")
	expect("owner projects", column(download("owner", "projects/export?format=csv"), 0), "ONE", "TWO")

	// Titles that a spreadsheet would run are neutralised; the filters hold.
	expect("tasks", column(download("veli", base+"/tasks/export?format=csv"), 1), "'"+formula, "Şifre ekranı")
	expect("my tasks", column(download("veli", base+"/tasks/export?format=csv&assignee=me"), 1), "'"+formula)
	expect("searched", column(download("veli", base+"/tasks/export?format=csv&q=ekran"), 1), "Şifre ekranı")
	var payload string
	f.must(f.pool.QueryRow(f.ctx, "SELECT payload::text FROM work_audit_events WHERE organization_id = $1 ORDER BY seq DESC LIMIT 1", f.orgs["a"]).Scan(&payload))
	if !strings.Contains(payload, `"searched": true`) || !strings.Contains(payload, `"rows": 1`) || strings.Contains(payload, "ekran") {
		t.Errorf("payload = %s", payload)
	}

	// veli does not see the conversation of somebody else in the inbox.
	expect("veli requests", column(download("veli", base+"/requests/export?format=csv"), 1), "Herkesin talebi")
	expect("owner requests", column(download("owner", base+"/requests/export?format=csv"), 1), "Herkesin talebi", "Sahibin talebi")
	refused(403, "izinsiz", "a", base+"/requests/export?format=csv")

	// Reports: totals of visible projects only, and only the own workload.
	expect("veli department", column(download("veli", "departments/"+department+"/dashboard/export?section=summary&format=csv"), 0))
	expect("owner department", column(download("owner", "departments/"+department+"/dashboard/export?section=summary&format=csv"), 0), "TWO")
	expect("veli workload", column(download("veli", base+"/dashboard/export?section=workload&format=csv"), 0), "Selin veli")
	expect("owner workload", column(download("owner", base+"/dashboard/export?section=workload&format=csv"), 0), "Selin owner", "Selin veli")
	download("owner", base+"/dashboard/export?section=trend&format=csv&days=7")
	download("owner", base+"/dashboard/export?section=sla&format=csv")

	// Numbers stay numbers in Excel.
	body := f.send(200, f.user("owner"), "a", http.MethodGet, "/v1/work/"+base+"/dashboard/export?section=summary&format=xlsx&locale=en", nil, nil)
	book, err := excelize.OpenReader(bytes.NewReader([]byte(body)))
	f.must(err)
	defer func() { _ = book.Close() }()
	sheet := book.GetSheetName(0)
	if head, _ := book.GetCellValue(sheet, "C1"); head != "Tasks" {
		t.Errorf("C1 = %q", head)
	}
	kind, err := book.GetCellType(sheet, "C2")
	f.must(err)
	if value, _ := book.GetCellValue(sheet, "C2"); value != "2" || kind == excelize.CellTypeSharedString || kind == excelize.CellTypeInlineString {
		t.Errorf("C2 = %q of type %v", value, kind)
	}

	refused(404, "veli", "a", "projects/"+two.Uuid.String()+"/tasks/export?format=csv")
	refused(404, "veli", "a", "projects/"+two.Uuid.String()+"/requests/export?format=csv")
	refused(404, "veli", "a", "projects/"+two.Uuid.String()+"/dashboard/export?section=sla&format=csv")
	refused(404, "owner", "b", base+"/tasks/export?format=csv")
	refused(404, "owner", "b", "departments/"+department+"/dashboard/export?section=sla&format=csv")
	refused(400, "owner", "a", base+"/tasks/export?format=pdf")
	refused(400, "owner", "a", base+"/tasks/export")
	refused(400, "owner", "a", base+"/dashboard/export?section=goals&format=csv")
	refused(400, "owner", "a", base+"/dashboard/export?section=trend&format=csv&days=8")

	// With the module off nothing is exported.
	off, resolver2 := http.NewServeMux(), resolver
	closed := usecase.New(stubEntitlements{enabled: map[int64]bool{}})
	work.RegisterTaskRoutes(off, closed, handler.NewTasks(tasks, rec), f.tokens, userIDsOf(f), resolver2)
	work.RegisterReportRoutes(off, closed, handler.NewReports(reports), f.tokens, userIDsOf(f), resolver2)
	work.RegisterProjectRoutes(off, closed, handler.NewProjects(projects, rec), f.tokens, userIDsOf(f), resolver2)
	for _, path := range []string{"projects/export?format=csv", base + "/tasks/export?format=csv", base + "/dashboard/export?section=sla&format=csv"} {
		req := httptest.NewRequest(http.MethodGet, "/v1/work/"+path, nil)
		req.Header.Set("Authorization", f.user("owner"))
		req.Header.Set(orgctx.HeaderName, "a")
		rr := httptest.NewRecorder()
		off.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Errorf("module off %s = %d", path, rr.Code)
		}
	}
}

func userIDsOf(f *requestFixture) userLoader {
	out := userLoader{}
	for _, u := range f.users {
		out[u.Uuid] = u.ID
	}
	return out
}
