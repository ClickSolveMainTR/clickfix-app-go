package work_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/google/uuid"
)

// TestOverdueNotices covers CF-297: off by default, who may turn it on, which
// tasks count as overdue in the organization's time zone, that only the
// managers who see the project hear of it, once per due date, and isolation.
func TestOverdueNotices(t *testing.T) {
	f := newRequestFixture(t)
	const get, put = http.MethodGet, http.MethodPut
	type obj = map[string]any

	projects := usecase.NewProjects(f.pool, f.q, f.access, f.access)
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.orgs["a"]: true, f.orgs["b"]: true}})
	resolver := codeResolver{orgs: f.orgs, admin: f.users["owner"].ID}
	notices := usecase.NewOverdueNotices(projects, memberScopes{resolver}, svc)
	ids := userLoader{}
	for _, u := range f.users {
		ids[u.Uuid] = u.ID
	}
	work.RegisterOverdueRoutes(f.mux, svc, handler.NewOverdueNotices(notices, activity.NewRecorder(f.q, nil)), f.tokens, ids, resolver)
	call := func(want int, as, org, method string, in any) obj {
		t.Helper()
		var out obj
		f.send(want, f.user(as), org, method, "/v1/work/overdue-notices/settings", in, &out)
		return out
	}
	ist, err := time.LoadLocation("Europe/Istanbul")
	f.must(err)
	run := func(now string) int {
		t.Helper()
		at, err := time.ParseInLocation("2006-01-02 15:04", now, ist)
		f.must(err)
		notices.SetClock(func() time.Time { return at })
		n, err := notices.Run(f.ctx)
		f.must(err)
		return n
	}
	f.exec(`UPDATE organizations SET timezone = 'Europe/Istanbul' WHERE id = ANY($1)`, []int64{f.orgs["a"], f.orgs["b"]})

	// ONE is private: owner and veli manage it, ali edits it; disi is not in it.
	one := f.project("a", "ONE", map[string]string{"owner": authz.Manager, "veli": authz.Manager, "ali": authz.Editor})
	other := f.project("b", "OTH", map[string]string{"owner": authz.Manager})
	number := int64(0)
	task := func(org string, p int64, due, category string) uuid.UUID {
		t.Helper()
		number++
		var id uuid.UUID
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO work_tasks (organization_id, project_id, number, title, status_id, priority_id, due_date)
			SELECT $1, $2, $3, 'Görev', (SELECT id FROM work_config_items WHERE organization_id = $1 AND kind = 'status' AND category = $5 ORDER BY sort_order LIMIT 1),
				(SELECT id FROM work_config_items WHERE organization_id = $1 AND kind = 'priority' AND is_default), $4::date
			RETURNING uuid`, f.orgs[org], p, number, due, category).Scan(&id))
		return id
	}
	late := task("a", one.ID, "2027-01-03", "todo")
	today := task("a", one.ID, "2027-01-04", "todo") // due today: not late yet
	task("a", one.ID, "2027-01-01", "done")          // finished
	gone := task("a", one.ID, "2027-01-02", "todo")  // deleted below
	f.exec(`UPDATE work_tasks SET deleted_at = now() WHERE uuid = $1`, gone)
	task("b", other.ID, "2027-01-01", "todo") // another organization, which has it off

	told := func() (users []int64, due []string) {
		t.Helper()
		rows, err := f.pool.Query(f.ctx, `SELECT payload FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.task.overdue' ORDER BY id`, f.orgs["a"])
		f.must(err)
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			f.must(rows.Scan(&raw))
			var ev struct {
				Data struct {
					TaskUUID uuid.UUID `json:"task_uuid"`
					DueDate  string    `json:"due_date"`
					UserIDs  []int64   `json:"user_ids"`
				} `json:"data"`
			}
			f.must(json.Unmarshal(raw, &ev))
			p := ev.Data
			if p.TaskUUID != late {
				t.Fatalf("told about %s", p.TaskUUID)
			}
			users, due = p.UserIDs, append(due, p.DueDate)
		}
		return users, due
	}

	// Off by default: nothing is told and nothing is kept.
	if got := call(200, "ali", "a", get, nil); got["enabled"] != false || got["can_manage"] != false {
		t.Fatalf("defaults = %v", got)
	}
	if n := run("2027-01-04 10:00"); n != 0 || f.count(`SELECT count(*) FROM work_task_overdue_notices`) != 0 {
		t.Fatalf("ran while off: %d", n)
	}

	// Only a work admin turns it on; it is audited once.
	call(403, "ali", "a", put, obj{"enabled": true})
	call(400, "owner", "a", put, obj{})
	if got := call(200, "owner", "a", put, obj{"enabled": true}); got["enabled"] != true || got["can_manage"] != true {
		t.Fatalf("settings = %v", got)
	}
	call(200, "owner", "a", put, obj{"enabled": true}) // no change
	if n := f.count(`SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.config.updated' AND payload->>'kind' = 'overdue_notices'`, f.orgs["a"]); n != 1 {
		t.Fatalf("audit entries = %d", n)
	}

	// The day ends in the organization's time zone: on 3 January at 23:30
	// nothing is late yet; just after midnight the task is.
	if n := run("2027-01-03 23:30"); n != 0 {
		t.Fatalf("told before the day ended: %d", n)
	}
	if n := run("2027-01-04 00:10"); n != 1 {
		t.Fatalf("told %d tasks, want 1", n)
	}
	users, due := told()
	want := []int64{f.users["owner"].ID, f.users["veli"].ID}
	slices.Sort(users)
	slices.Sort(want)
	if !slices.Equal(users, want) || len(due) != 1 || due[0] != "2027-01-03" {
		t.Fatalf("told %v about %v, want the managers %v", users, due, want)
	}
	// Once per due date; a new date arms it again.
	if n := run("2027-01-04 10:00"); n != 0 {
		t.Fatalf("told again: %d", n)
	}
	f.exec(`UPDATE work_tasks SET deleted_at = now() WHERE uuid = $1`, today)
	f.exec(`UPDATE work_tasks SET due_date = '2027-01-05' WHERE uuid = $1`, late)
	if n := run("2027-01-06 09:00"); n != 1 {
		t.Fatalf("moved date told %d", n)
	}
	if _, due = told(); len(due) != 2 || due[1] != "2027-01-05" {
		t.Fatalf("due dates = %v", due)
	}
	// A manager who loses the project no longer hears of it.
	f.must(f.access.Write(f.ctx, f.q, f.orgs["a"], nil, []authz.Tuple{{Object: authz.Object{Type: authz.TypeProject, ID: one.ID}, Relation: authz.Manager, Subject: authz.User(f.users["veli"].ID)}}))
	f.exec(`UPDATE work_tasks SET due_date = '2027-01-06' WHERE uuid = $1`, late)
	if n := run("2027-01-07 09:00"); n != 1 {
		t.Fatalf("told %d", n)
	}
	if users, _ = told(); !slices.Equal(users, []int64{f.users["owner"].ID}) {
		t.Fatalf("told %v after veli left", users)
	}
	// Turned off, nothing more.
	call(200, "owner", "a", put, obj{"enabled": false})
	f.exec(`UPDATE work_tasks SET due_date = '2027-01-07' WHERE uuid = $1`, late)
	if n := run("2027-01-08 09:00"); n != 0 {
		t.Fatalf("told while off: %d", n)
	}
	if n := f.count(`SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.task.overdue'`, f.orgs["b"]); n != 0 {
		t.Fatalf("other organization told: %d", n)
	}
}
