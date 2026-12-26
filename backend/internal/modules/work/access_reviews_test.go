package work_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// reviews is the access fixture with the review routes. ops (managed by boss)
// has boss, agent and, through the team, lead; sales (managed by sales) has
// agent and keeper; temp, sales and admin are in no department.
type reviews struct {
	*explained
	run *usecase.AccessReviewRun
}

func newReviews(t *testing.T) *reviews {
	f := &reviews{explained: newExplained(t)}
	scopes, ids := orgResolver{}, userLoader{}
	for _, u := range f.users {
		ids[u.Uuid] = u.ID
	}
	for name, sc := range map[string]orgctx.Scope{"a": f.a, "b": f.b} {
		sc.Permissions = []string{rbac.PermTenantWorkAccess}
		scopes[name+"/member"] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}
		scopes[name+"/admin"] = sc
		sc.Support = true
		scopes[name+"/support"] = sc
		sc.Support, sc.Permissions = false, nil
		scopes[name+"/none"] = sc
	}
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.a.ID: true, f.b.ID: true}})
	work.RegisterAccessReviewRoutes(f.mux, svc, handler.NewAccessReviews(usecase.NewAccessReviews(usecase.NewAccess(f.pool, f.q, f.access)), f.rec), f.token, ids, scopes)
	f.run = usecase.NewAccessReviewRun(f.pool, f.q, svc, f.rec)
	f.exec(`UPDATE organization_member_roles mr SET role_id = r.id FROM organization_members om, roles r
		WHERE om.id = mr.member_id AND om.organization_id = $1 AND om.user_id = $2 AND r.slug = 'admin' AND r.scope = 'tenant' AND r.organization_id IS NULL`, f.a.ID, f.users["admin"].ID)
	for user, department := range map[string]string{"boss": f.ops, "agent": f.ops, "keeper": f.sales} {
		f.join(department, user)
	}
	f.join(f.sales, "agent")
	return f
}

func (f *reviews) join(department, user string) {
	f.Helper()
	f.exec("INSERT INTO department_members (organization_id, department_id, user_id) SELECT organization_id, id, $2 FROM departments WHERE uuid = $1", department, f.users[user].ID)
}

func (f *reviews) list(sql string, args ...any) []string {
	f.Helper()
	rows, err := f.pool.Query(context.Background(), sql, args...)
	f.must(err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	f.must(err)
	return out
}

// on turns the reviews on as if that had been done before the day.
func (f *reviews) on(next time.Time) {
	f.Helper()
	f.call(200, "admin", "a/admin", "PUT", "access-reviews/settings", obj{"enabled": true})
	f.exec("UPDATE work_access_review_settings SET next_run_at = $2 WHERE organization_id = $1", f.a.ID, next)
}

func (f *reviews) at(now time.Time) int {
	f.Helper()
	f.run.Now = func() time.Time { return now }
	n, err := f.run.Run(context.Background())
	f.must(err)
	return n
}

// made is "period department: people" per review of the organization.
func (f *reviews) made(org int64) []string {
	f.Helper()
	return f.list(`SELECT v.period || ' ' || COALESCE(d.name, '-') || ': ' || (SELECT string_agg(u.name, ' ' ORDER BY u.name) FROM work_access_review_people p JOIN users u ON u.id = p.user_id WHERE p.review_id = v.id)
		FROM work_access_reviews v LEFT JOIN departments d ON d.id = v.department_id WHERE v.organization_id = $1 ORDER BY v.period, d.name NULLS LAST`, org)
}

func (f *reviews) same(what string, got []string, want ...string) {
	f.Helper()
	if !slices.Equal(got, want) {
		f.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

// review is the uuid of the review of a department, or of nobody's with "".
func (f *reviews) review(department string) string {
	f.Helper()
	got := f.list(`SELECT v.uuid::text FROM work_access_reviews v LEFT JOIN departments d ON d.id = v.department_id
		WHERE v.organization_id = $1 AND COALESCE(d.uuid::text, '') = $2 ORDER BY v.period DESC LIMIT 1`, f.a.ID, department)
	if len(got) != 1 {
		f.Fatalf("no review of %q", department)
	}
	return "access-reviews/" + got[0]
}

func (f *reviews) person(review, user string) string {
	return review + "/people/" + f.users[user].Uuid.String()
}

var january = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

// TestAccessReviewsAreMadeOnTime: the done condition of TMS-88.
func TestAccessReviewsAreMadeOnTime(t *testing.T) {
	f := newReviews(t)
	first := []string{"2027-01-01 Operasyon: agent boss lead", "2027-01-01 Satış: agent keeper", "2027-01-01 -: admin sales temp"}

	// Off by default; turning them on waits for the next quarter.
	if n := f.at(january.AddDate(5, 0, 0)); n != 0 {
		t.Errorf("made %d while off", n)
	}
	out := f.call(200, "admin", "a/admin", "PUT", "access-reviews/settings", obj{"enabled": true})
	next, err := time.Parse(time.RFC3339, out["next_run_at"].(string))
	f.must(err)
	if d := time.Until(next); d <= 0 || d > 93*24*time.Hour || next.Day() != 1 || (next.Month()-1)%3 != 0 {
		t.Errorf("next run = %v", next)
	}

	f.on(january)
	if n := f.at(january.Add(-time.Second)); n != 0 || len(f.made(f.a.ID)) != 0 {
		t.Errorf("made %d before the quarter", n)
	}
	// Two workers on the day make one set.
	f.run.Now = func() time.Time { return january.Add(4 * time.Hour) }
	var wg sync.WaitGroup
	counts, errs := make([]int, 4), make([]error, 4)
	for i := range counts {
		wg.Go(func() { counts[i], errs[i] = f.run.Run(context.Background()) })
	}
	wg.Wait()
	slices.Sort(counts)
	if !slices.Equal(counts, []int{0, 0, 0, 3}) || slices.ContainsFunc(errs, func(err error) bool { return err != nil }) {
		t.Errorf("together: %v, %v", counts, errs)
	}
	f.same("first quarter", f.made(f.a.ID), first...)
	f.same("other organization", f.made(f.b.ID))
	f.same("due", f.list("SELECT DISTINCT to_char(due_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24') FROM work_access_reviews WHERE organization_id = $1", f.a.ID), "2027-01-15 04")
	if n := f.at(january.AddDate(0, 3, 0).Add(-time.Second)); n != 0 {
		t.Errorf("made %d again in the quarter", n)
	}

	// A missed first day is made up for, in the same quarter.
	if n := f.at(january.AddDate(0, 3, 9)); n != 3 {
		t.Errorf("second quarter = %d", n)
	}
	// Quarters nobody was there for are not made afterwards; the year turns.
	if n := f.at(january.AddDate(1, 0, 0)); n != 3 {
		t.Errorf("next year = %d", n)
	}
	f.same("periods", f.list("SELECT DISTINCT period::text FROM work_access_reviews WHERE organization_id = $1 ORDER BY 1", f.a.ID), "2027-01-01", "2027-04-01", "2028-01-01")
	f.same("next", f.list("SELECT to_char(next_run_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') FROM work_access_review_settings WHERE organization_id = $1", f.a.ID), "2028-04-01")
	f.same("events", f.list("SELECT event_name || ' ' || count(*) FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.access_review.%' GROUP BY event_name ORDER BY 1", f.a.ID),
		"work.access_review.created 9", "work.access_review.settings_updated 1")

	// Without the module nothing is made, and nothing is lost.
	gate := usecase.New(stubEntitlements{enabled: map[int64]bool{}})
	off := usecase.NewAccessReviewRun(f.pool, f.q, gate, f.rec)
	off.Now = func() time.Time { return january.AddDate(1, 3, 0) }
	if n, err := off.Run(context.Background()); n != 0 || err != nil {
		t.Errorf("without the module: %d, %v", n, err)
	}
	f.call(200, "admin", "a/admin", "PUT", "access-reviews/settings", obj{"enabled": false})
	if n := f.at(january.AddDate(1, 3, 0)); n != 0 {
		t.Errorf("made %d after turning off", n)
	}
	if out := f.call(200, "admin", "a/admin", "GET", "access-reviews/settings", nil); out["enabled"] != false || out["next_run_at"] != nil {
		t.Errorf("settings = %v", out)
	}
}

func TestAccessReviewPeople(t *testing.T) {
	f := newReviews(t)
	// Not reviewed: who cannot open the module or whose account is closed.
	f.exec("DELETE FROM organization_member_roles WHERE organization_id = $1 AND member_id IN (SELECT id FROM organization_members WHERE organization_id = $1 AND user_id = $2)", f.a.ID, f.users["temp"].ID)
	f.exec("UPDATE users SET status = 'disabled' WHERE id = $1", f.users["keeper"].ID)
	f.on(january)
	f.at(january)
	f.same("made", f.made(f.a.ID), "2027-01-01 Operasyon: agent boss lead", "2027-01-01 Satış: agent", "2027-01-01 -: admin sales")
}

func TestAccessReviewRules(t *testing.T) {
	f := newReviews(t)
	f.on(january)
	f.at(january)
	ops, sales, rest := f.review(f.ops), f.review(f.sales), f.review("")
	names := func(page obj) (out []string) {
		for _, raw := range page["items"].([]any) {
			d, _ := raw.(obj)["department"].(obj)
			out = append(out, fmt.Sprint(d["name"], " ", raw.(obj)["status"], " ", raw.(obj)["reviewed_count"], "/", raw.(obj)["people_count"]))
		}
		return out
	}
	see := func(user, org string, want ...string) {
		t.Helper()
		f.same(user+" sees", names(f.call(200, user, org, "GET", "access-reviews", nil)), want...)
	}
	see("boss", "a/member", "Operasyon open 0/3")
	see("sales", "a/member", "Satış open 0/2")
	see("agent", "a/member")
	see("admin", "a/admin", "Operasyon open 0/3", "Satış open 0/2", "<nil> open 0/3")
	see("admin", "b/admin")

	// Nobody else learns that a review exists, in no organization.
	for _, c := range []struct{ user, org, review string }{
		{"sales", "a/member", ops}, {"agent", "a/member", ops}, {"boss", "a/member", rest}, {"admin", "b/admin", ops}, {"boss", "a/member", "access-reviews/" + uuid.NewString()},
	} {
		for _, path := range []string{"", "/people", "/people/" + f.users["agent"].Uuid.String() + "/access", "/people/" + f.users["agent"].Uuid.String() + "/grants"} {
			f.call(404, c.user, c.org, "GET", c.review+path, nil)
		}
		f.call(404, c.user, c.org, "POST", f.person(c.review, "agent")+"/review", nil)
	}
	f.as("boss", 404, "GET", f.person(ops, "keeper")+"/access", nil) // not in this review
	f.as("boss", 404, "POST", f.person(ops, "keeper")+"/review", nil)
	for _, path := range []string{"access-reviews", ops, ops + "/people"} {
		f.call(403, "boss", "a/none", "GET", path, nil)
	}
	f.as("boss", 403, "GET", "access-reviews/settings", nil)
	f.as("boss", 403, "PUT", "access-reviews/settings", obj{"enabled": false})
	f.call(400, "admin", "a/admin", "PUT", "access-reviews/settings", obj{})
	f.as("boss", 400, "GET", "access-reviews?status=late", nil)

	may := func(user, org, review string) (out []string) {
		t.Helper()
		for _, raw := range f.call(200, user, org, "GET", review+"/people", nil)["items"].([]any) {
			if p := raw.(obj); p["can_review"] == true {
				out = append(out, p["user"].(obj)["name"].(string))
			}
		}
		return out
	}
	// Nobody reviews themselves, and nobody in the name of somebody else.
	f.same("boss may", may("boss", "a/member", ops), "agent", "lead")
	// The only admin has nobody else to review them.
	f.same("admin may", may("admin", "a/admin", rest), "admin", "sales", "temp")
	f.same("support may", may("admin", "a/support", ops))
	if e := f.as("boss", 403, "POST", f.person(ops, "boss")+"/review", nil); e["code"] != "WORK_ACCESS_REVIEW_FORBIDDEN" {
		t.Errorf("self review = %v", e)
	}
	f.call(403, "admin", "a/support", "POST", f.person(ops, "agent")+"/review", nil)

	f.as("boss", 200, "POST", f.person(ops, "agent")+"/review", nil)
	f.call(200, "admin", "a/admin", "POST", f.person(ops, "agent")+"/review", nil) // changes nothing
	f.call(200, "admin", "a/admin", "POST", f.person(ops, "boss")+"/review", nil)
	see("boss", "a/member", "Operasyon open 2/3")
	if out := f.as("boss", 200, "POST", f.person(ops, "lead")+"/review", nil); out["status"] != "completed" {
		t.Errorf("last person: %v", out)
	}
	f.same("reviewers", f.list(`SELECT u.name || ' by ' || b.name FROM work_access_review_people p JOIN users u ON u.id = p.user_id JOIN users b ON b.id = p.reviewed_by WHERE p.organization_id = $1 ORDER BY 1`, f.a.ID),
		"agent by boss", "boss by admin", "lead by boss")
	f.same("events", f.list("SELECT event_name || ' ' || count(*) FROM outbox_events WHERE organization_id = $1 AND event_name IN ('work.access_review.reviewed', 'work.access_review.completed') GROUP BY event_name ORDER BY 1", f.a.ID),
		"work.access_review.completed 1", "work.access_review.reviewed 3")
	f.same("open ones", names(f.call(200, "admin", "a/admin", "GET", "access-reviews?status=open", nil)), "Satış open 0/2", "<nil> open 0/3")

	// Two people finish a review together: one completion.
	var wg sync.WaitGroup
	svc := usecase.NewAccessReviews(usecase.NewAccess(f.pool, f.q, f.access))
	scope := f.a
	scope.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}
	done := make([]int, 2)
	for i, user := range []string{"agent", "keeper"} {
		wg.Go(func() {
			ctx := orgctx.WithOrganizationID(context.Background(), f.a.ID)
			_, entries, err := svc.Review(ctx, scope, f.users["admin"].ID, uuid.MustParse(strings.TrimPrefix(sales, "access-reviews/")), f.users[user].Uuid)
			if err != nil {
				t.Error(err)
			}
			for _, e := range entries {
				u := f.users["admin"].ID
				f.rec.Record(ctx, &u, e.Action, e.Resource, &e.ResourceUUID, e.Payload, nil)
			}
			done[i] = len(entries)
		})
	}
	wg.Wait()
	if done[0]+done[1] != 3 {
		t.Errorf("entries = %v, want one completion", done)
	}

	// Whoever leaves the organization keeps no review open.
	f.call(200, "admin", "a/admin", "POST", f.person(rest, "sales")+"/review", nil)
	f.exec("DELETE FROM organization_members WHERE organization_id = $1 AND user_id IN ($2, $3)", f.a.ID, f.users["temp"].ID, f.users["admin"].ID)
	if out := f.call(200, "admin", "a/admin", "GET", rest, nil); out["status"] != "completed" || out["people_count"] != float64(1) {
		t.Errorf("after leaving: %v", out)
	}
}

// An organization with one admin can still finish; a newer quarter closes what
// is left.
func TestAccessReviewAlone(t *testing.T) {
	f := newReviews(t)
	f.on(january)
	f.at(january)
	rest := f.review("")
	f.call(200, "admin", "a/admin", "POST", f.person(rest, "admin")+"/review", nil)

	ops := f.review(f.ops)
	f.at(january.AddDate(0, 3, 0))
	if e := f.as("boss", 409, "POST", f.person(ops, "agent")+"/review", nil); e["code"] != "WORK_ACCESS_REVIEW_CLOSED" {
		t.Errorf("old review = %v", e)
	}
	if out := f.as("boss", 200, "GET", ops, nil); out["status"] != "missed" {
		t.Errorf("old review = %v", out)
	}
	if page := f.as("boss", 200, "GET", "access-reviews?status=missed&limit=1&offset=5", nil); page["total"] != float64(1) {
		t.Errorf("past the end: %v", page)
	}
}

// TestAccessReviewShowsAndRevokes: the lists, what they hide, and taking access
// away with the endpoints that exist.
func TestAccessReviewShowsAndRevokes(t *testing.T) {
	f := newReviews(t)
	agent := f.users["agent"].Uuid.String()
	member := "projects/" + f.restrictedUUID + "/members/" + agent
	f.as("boss", 200, "PUT", member, obj{"role": "editor"})
	f.exec(`INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id) VALUES ($1, 'project', $2, 'viewer', 'user', $3)`, f.a.ID, f.private, f.users["agent"].ID)
	f.as("sales", 200, "PUT", f.role("department", f.sales, "viewer", "agent"), nil)
	f.as("boss", 200, "PUT", f.role("team", f.team.Uuid.String(), "viewer", "agent"), nil)
	custom := f.create("Planlayıcı", "view", "edit")
	f.as("boss", 200, "PUT", f.role("department", f.ops, custom, "agent"), nil)
	f.on(january)
	f.at(january)
	ops, sales := f.review(f.ops), f.review(f.sales)

	projects := func(user, org, review string) (out []string) {
		t.Helper()
		page := f.call(200, user, org, "GET", f.person(review, "agent")+"/access", nil)
		for _, raw := range page["items"].([]any) {
			out = append(out, raw.(obj)["project"].(obj)["key"].(string))
		}
		if page["total"] != float64(len(out)) {
			t.Errorf("%s: total %v tells of hidden projects: %v", user, page["total"], out)
		}
		return out
	}
	grants := func(user, org, review string) (out []string) {
		t.Helper()
		for _, raw := range f.call(200, user, org, "GET", f.person(review, "agent")+"/grants", nil)["items"].([]any) {
			g := raw.(obj)
			s := fmt.Sprint(g["scope"].(obj)["type"], " ", g["scope"].(obj)["name"], " ", g["role"])
			if c, ok := g["custom_role"].(obj); ok {
				s += " " + c["name"].(string)
			}
			if g["can_revoke"] == true {
				s += " x"
			}
			out = append(out, s)
		}
		return out
	}
	f.same("projects for boss", projects("boss", "a/member", ops), "IN", "PR", "RE")
	f.same("projects for sales", projects("sales", "a/member", sales), "IN")
	f.same("projects for admin", projects("admin", "a/admin", ops), "IN", "RE")
	f.same("grants for boss", grants("boss", "a/member", ops), "department Operasyon custom Planlayıcı x", "team Ekip viewer x", "project PR viewer x", "project RE editor x")
	f.same("grants for sales", grants("sales", "a/member", sales), "department Satış viewer x")
	// An admin may take any role away, but is not a manager of the project.
	f.same("grants for admin", grants("admin", "a/admin", ops), "department Operasyon custom Planlayıcı x", "department Satış viewer x", "team Ekip viewer x", "project RE editor")

	f.as("boss", 200, "DELETE", member, nil)
	f.as("boss", 200, "DELETE", f.role("department", f.ops, custom, "agent"), nil)
	f.as("boss", 200, "DELETE", f.role("team", f.team.Uuid.String(), "viewer", "agent"), nil)
	f.same("grants after", grants("boss", "a/member", ops), "project PR viewer x")
	f.same("projects after", projects("boss", "a/member", ops), "IN", "PR")
	// The last manager of a project stays.
	boss := "projects/" + f.restrictedUUID + "/members/" + f.users["boss"].Uuid.String()
	if e := f.as("boss", 409, "DELETE", boss, nil); e["code"] != "PROJECT_LAST_MANAGER" {
		t.Errorf("last manager = %v", e)
	}
}

// Who hears of a review: the managers; the admins where there is none, or when
// the only manager is in the review.
func TestAccessReviewRecipients(t *testing.T) {
	f := newReviews(t)
	f.on(january)
	f.at(january)
	lookup := notifications.DBLookup{Q: f.q}
	told := func(review string) (out []string) {
		t.Helper()
		info, err := lookup.AccessReview(context.Background(), f.a.ID, uuid.MustParse(strings.TrimPrefix(review, "access-reviews/")))
		f.must(err)
		for name, u := range f.users {
			if slices.Contains(info.ReviewerIDs, u.ID) {
				out = append(out, name)
			}
		}
		slices.Sort(out)
		return out
	}
	f.same("sales", told(f.review(f.sales)), "sales")
	f.same("ops", told(f.review(f.ops)), "admin", "boss")
	f.same("no department", told(f.review("")), "admin")
	f.call(200, "admin", "a/admin", "PUT", f.role("department", f.ops, "manager", "keeper"), nil)
	f.same("two managers", told(f.review(f.ops)), "boss", "keeper")
	f.exec("DELETE FROM work_relation_tuples WHERE organization_id = $1 AND object_type = 'department' AND relation = 'manager'", f.a.ID)
	f.same("no manager", told(f.review(f.sales)), "admin")
	if info, err := lookup.AccessReview(context.Background(), f.b.ID, uuid.MustParse(strings.TrimPrefix(f.review(f.sales), "access-reviews/"))); err != nil || len(info.ReviewerIDs) != 0 {
		t.Errorf("another organization: %+v, %v", info, err)
	}
}

// Finished and replaced reviews are access records; an open one is not, however
// late (TMS-83).
func TestAccessReviewRetention(t *testing.T) {
	f := newReviews(t)
	f.on(january)
	f.at(january)
	f.call(200, "admin", "a/admin", "POST", f.person(f.review(f.sales), "agent")+"/review", nil)
	f.call(200, "admin", "a/admin", "POST", f.person(f.review(f.sales), "keeper")+"/review", nil)
	count := func(at time.Time) int64 {
		t.Helper()
		days := db.CountWorkRetentionDueParams{OrganizationID: f.a.ID}
		days.At.Time, days.At.Valid = at, true
		days.AccessRecordDays.Int32, days.AccessRecordDays.Valid = 30, true
		n, err := f.q.CountWorkRetentionDue(context.Background(), days)
		f.must(err)
		p := db.PurgeWorkAccessReviewsParams{OrganizationID: f.a.ID, LimitCount: 100}
		p.Before.Time, p.Before.Valid = at.AddDate(0, 0, -30), true
		gone, err := f.q.PurgeWorkAccessReviews(context.Background(), p)
		f.must(err)
		if gone != n.AccessRecords {
			t.Errorf("counted %d, purged %d", n.AccessRecords, gone)
		}
		return gone
	}
	if n := count(january.AddDate(0, 0, 40)); n != 0 {
		t.Errorf("too early: %d", n)
	}
	if n := count(january.AddDate(0, 0, 50)); n != 1 {
		t.Errorf("completed ones = %d, want 1", n)
	}
	f.at(january.AddDate(0, 3, 0))
	if n := count(january.AddDate(0, 3, 1)); n != 2 {
		t.Errorf("replaced ones = %d, want 2", n)
	}
	if got := f.made(f.a.ID); len(got) != 3 {
		t.Errorf("left: %v", got)
	}
}
