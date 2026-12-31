package work_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
)

// memberScopes gives the job the same scopes the routes get.
type memberScopes struct{ codeResolver }

func (m memberScopes) ResolveMember(ctx context.Context, org, user int64) (orgctx.Scope, error) {
	for ref, id := range m.orgs {
		if id == org {
			return m.Resolve(ctx, ref, user)
		}
	}
	return orgctx.Scope{}, orgctx.ErrNotMember
}

// TestMorningSummary covers CF-296: off by default, the settings and who may
// change them, one summary a working day at its start, what each person sees
// in it (projects they edit, requests they see in the inbox, private
// projects), the pre-analysis and pull requests of a request, isolation and
// audit.
func TestMorningSummary(t *testing.T) {
	f := newRequestFixture(t)
	checkAudit(t, f.orgs["a"], "work.tasks.created")
	const get, post, put = http.MethodGet, http.MethodPost, http.MethodPut
	type obj = map[string]any

	projects := usecase.NewProjects(f.pool, f.q, f.access, f.access)
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.orgs["a"]: true, f.orgs["b"]: true}})
	inbox := map[int64]bool{f.users["owner"].ID: true, f.users["ali"].ID: true, f.users["veli"].ID: true, f.users["disi"].ID: true}
	resolver := codeResolver{orgs: f.orgs, admin: f.users["owner"].ID, inbox: inbox}
	morning := usecase.NewMorningSummaries(projects, memberScopes{resolver}, svc)
	ids := userLoader{}
	for _, u := range f.users {
		ids[u.Uuid] = u.ID
	}
	work.RegisterMorningSummaryRoutes(f.mux, svc, handler.NewMorningSummaries(morning, activity.NewRecorder(f.q, nil)), f.tokens, ids, resolver)
	call := func(want int, as, org, method, path string, in any) obj {
		t.Helper()
		var out obj
		f.send(want, f.user(as), org, method, "/v1/work/"+path, in, &out)
		return out
	}
	ist, err := time.LoadLocation("Europe/Istanbul")
	f.must(err)
	at := func(s string) time.Time {
		t.Helper()
		v, err := time.ParseInLocation("2006-01-02 15:04", s, ist)
		f.must(err)
		return v
	}
	run := func(now string) int {
		t.Helper()
		morning.SetClock(func() time.Time { return at(now) })
		n, err := morning.Run(f.ctx)
		f.must(err)
		return n
	}
	f.exec(`UPDATE organizations SET timezone = 'Europe/Istanbul' WHERE id = ANY($1)`, []int64{f.orgs["a"], f.orgs["b"]})

	// Two private projects; veli only views ONE, disi only edits TWO.
	one := f.project("a", "ONE", map[string]string{"owner": authz.Manager, "ali": authz.Editor, "veli": authz.Viewer})
	two := f.project("a", "TWO", map[string]string{"owner": authz.Manager, "disi": authz.Editor})
	came := func(p uuid.UUID, subject, assignee, when string) uuid.UUID {
		t.Helper()
		conv := f.conversation("a", f.contact("a", "Ayşe", 0), subject, assignee)
		f.send(200, f.user("owner"), "a", put, "/v1/work/requests/"+conv.Uuid.String(), obj{"project_uuid": p}, nil)
		f.exec(`UPDATE conversations SET created_at = $2 WHERE id = $1`, conv.ID, at(when))
		return conv.Uuid
	}
	// Monday 4 January 2027: the night is Friday 18:00 to Monday 09:00.
	night := came(one.Uuid, "Gece gelen", "", "2027-01-02 22:00")
	hidden := came(one.Uuid, "Başkasına atanmış", "disi", "2027-01-03 03:00") // ali does not see it in the inbox
	other := came(two.Uuid, "İkinci proje", "", "2027-01-04 07:00")
	came(one.Uuid, "Gündüz gelen", "", "2027-01-01 12:00") // in the working day

	// Off by default: nothing is made and the page says so.
	if got := call(200, "ali", "a", get, "morning-summary/settings", nil); got["enabled"] != false || got["can_manage"] != false || got["start_hour"] != 9.0 || got["end_hour"] != 18.0 {
		t.Fatalf("defaults = %v", got)
	}
	if n := run("2027-01-04 09:05"); n != 0 || f.count(`SELECT count(*) FROM work_morning_summaries WHERE organization_id = $1`, f.orgs["a"]) != 0 {
		t.Fatalf("ran while off: %d", n)
	}
	if got := call(200, "ali", "a", get, "morning-summary", nil); got["enabled"] != false || got["summary"] != nil {
		t.Fatalf("off = %v", got)
	}

	// Only a work admin turns it on; the hours are checked; it is audited.
	call(403, "ali", "a", put, "morning-summary/settings", obj{"enabled": true})
	call(400, "owner", "a", put, "morning-summary/settings", obj{})
	call(400, "owner", "a", put, "morning-summary/settings", obj{"start_hour": 18, "end_hour": 9})
	call(400, "owner", "a", put, "morning-summary/settings", obj{"start_hour": 24})
	if got := call(200, "owner", "a", put, "morning-summary/settings", obj{"enabled": true}); got["enabled"] != true || got["can_manage"] != true || got["timezone"] != "Europe/Istanbul" {
		t.Fatalf("settings = %v", got)
	}
	call(200, "owner", "a", put, "morning-summary/settings", obj{"enabled": true, "start_hour": 9}) // no change
	if n := f.count(`SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.config.updated' AND payload->>'kind' = 'morning_summary'`, f.orgs["a"]); n != 1 {
		t.Fatalf("audit entries = %d", n)
	}

	// Not before the working day, not on a weekend.
	if n := run("2027-01-04 08:55") + run("2027-01-02 10:00"); n != 0 {
		t.Fatalf("sent early or on a weekend: %d", n)
	}
	// At its start each person with something in it hears of it, once.
	if n := run("2027-01-04 09:05"); n != 3 {
		t.Fatalf("told %d, want owner, ali and disi", n)
	}
	if n := run("2027-01-04 09:15"); n != 0 {
		t.Fatalf("told again: %d", n)
	}
	if n := f.count(`SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.morning_summary.ready'`, f.orgs["a"]); n != 3 {
		t.Fatalf("events = %d", n)
	}
	var day string
	f.must(f.pool.QueryRow(f.ctx, `SELECT day::text FROM work_morning_summaries WHERE organization_id = $1`, f.orgs["a"]).Scan(&day))
	if day != "2027-01-04" {
		t.Fatalf("day = %s", day)
	}

	// Each person sees what they may: ali the request of ONE he sees in the
	// inbox, disi only TWO (not ONE, though one of its requests is assigned to
	// disi), the manager both projects and every request.
	seen := func(as string) []string {
		t.Helper()
		got := call(200, as, "a", get, "morning-summary", nil)
		s := got["summary"].(obj)
		out := []string{}
		for _, r := range s["requests"].([]any) {
			out = append(out, r.(obj)["uuid"].(string))
		}
		return out
	}
	same := func(as string, want ...uuid.UUID) {
		t.Helper()
		got := seen(as)
		if len(got) != len(want) {
			t.Fatalf("%s sees %v, want %v", as, got, want)
		}
		for i := range want {
			if got[i] != want[i].String() {
				t.Fatalf("%s sees %v, want %v", as, got, want)
			}
		}
	}
	same("ali", night)
	same("disi", other) // hidden is assigned to disi but in ONE, which disi is not in
	same("owner", night, hidden, other)
	same("veli")    // views ONE only: not his work
	same("izinsiz") // no inbox
	if got := call(200, "owner", "b", get, "morning-summary", nil); got["enabled"] != false {
		t.Fatalf("other organization = %v", got)
	}

	// The pre-analysis and the pull request of a request come with it.
	f.exec(`INSERT INTO work_pre_analyses (organization_id, conversation_id, project_id, status, summary, acceptance, questions)
		SELECT organization_id, id, $2, 'ready', 'x', '{a,b}', '{soru}' FROM conversations WHERE uuid = $1`, night, one.ID)
	var task obj
	f.send(201, f.user("ali"), "a", post, "/v1/work/requests/"+night.String()+"/tasks", obj{"project_uuid": one.Uuid, "title": "Düzelt"}, &task)
	f.exec(`WITH r AS (INSERT INTO work_git_repositories (organization_id, project_id, provider, repository, webhook_secret_enc) VALUES ($1, $2, 'github', 'acme/shop', 'x') RETURNING id)
		INSERT INTO work_task_git_links (organization_id, task_id, repository_id, kind, external_id, title, url, state, source_at)
		SELECT $1, t.id, r.id, 'pull_request', '7', '#7', 'https://github.com/acme/shop/pull/7', 'draft', now() FROM r, work_tasks t WHERE t.uuid = $3`,
		f.orgs["a"], one.ID, task["uuid"])
	got := call(200, "ali", "a", get, "morning-summary", nil)["summary"].(obj)
	row := got["requests"].([]any)[0].(obj)
	counts := got["counts"].(obj)
	if a := row["analysis"].(obj); a["status"] != "ready" || a["questions"] != 1.0 || a["acceptance"] != 2.0 ||
		len(row["pull_requests"].([]any)) != 1 || row["project"].(obj)["private"] != true ||
		counts["requests"] != 1.0 || counts["ready"] != 1.0 || counts["attention"] != 1.0 || counts["pull_requests"] != 1.0 {
		t.Fatalf("summary = %v", got)
	}

	// Off again: no summary the next day and the page is empty.
	call(200, "owner", "a", put, "morning-summary/settings", obj{"enabled": false})
	if n := run("2027-01-05 09:05"); n != 0 {
		t.Fatalf("sent while off: %d", n)
	}
	if got := call(200, "ali", "a", get, "morning-summary", nil); got["enabled"] != false || got["summary"] != nil {
		t.Fatalf("off again = %v", got)
	}
}

// The night before a Monday starts on Friday evening; a weekend has none.
func TestMorningWindow(t *testing.T) {
	ist, _ := time.LoadLocation("Europe/Istanbul")
	from, to, ok := usecase.MorningWindow(time.Date(2027, 1, 4, 10, 0, 0, 0, ist), ist, 9, 18)
	if !ok || !from.Equal(time.Date(2027, 1, 1, 18, 0, 0, 0, ist)) || !to.Equal(time.Date(2027, 1, 4, 9, 0, 0, 0, ist)) {
		t.Fatalf("monday: %v %v %v", from, to, ok)
	}
	from, to, ok = usecase.MorningWindow(time.Date(2027, 1, 5, 10, 0, 0, 0, ist), ist, 8, 24)
	if !ok || !from.Equal(time.Date(2027, 1, 5, 0, 0, 0, 0, ist)) || !to.Equal(time.Date(2027, 1, 5, 8, 0, 0, 0, ist)) {
		t.Fatalf("tuesday: %v %v %v", from, to, ok)
	}
	if _, _, ok := usecase.MorningWindow(time.Date(2027, 1, 3, 10, 0, 0, 0, ist), ist, 9, 18); ok {
		t.Fatal("sunday has a window")
	}
}
