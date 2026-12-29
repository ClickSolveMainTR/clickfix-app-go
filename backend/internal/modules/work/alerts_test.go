package work_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// alarms is the custom role fixture with the alarm routes and the job.
type alarms struct {
	*customRoles
	stepped bool
	scan    *usecase.AlertScan
}

func newAlarms(t *testing.T) *alarms {
	a := &alarms{customRoles: newCustomRoles(t), stepped: true}
	scopes, ids := orgResolver{}, userLoader{}
	for _, u := range a.users {
		ids[u.Uuid] = u.ID
	}
	for name, sc := range map[string]orgctx.Scope{"a": a.a, "b": a.b} {
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}
		scopes[name+"/admin"] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantAuditRead}
		scopes[name+"/auditor"] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin, rbac.PermTenantAuditRead}
		scopes[name+"/reader"] = sc
		sc.Support = true
		scopes[name+"/support"] = sc
	}
	stepUp := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !a.stepped {
				response.StepUpRequired(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{a.a.ID: true, a.b.ID: true}})
	work.RegisterAlertRoutes(a.mux, svc, handler.NewAlerts(usecase.NewAlerts(a.pool, a.q), a.rec), a.token, ids, scopes, stepUp)
	a.scan = usecase.NewAlertScan(a.pool, a.q, a.rec)
	a.run() // what the fixture did
	return a
}

// did writes n records as if the person had done something n times.
func (a *alarms) did(user, action string, n int, payload obj) {
	a.Helper()
	ctx := orgctx.WithOrganizationID(context.Background(), a.a.ID)
	id := a.users[user].ID
	resource := action[:len("work.")+slices.Index([]byte(action[len("work."):]), '.')]
	for range n {
		a.must(audit.Append(ctx, a.q, a.a.ID, audit.Entry{Actor: audit.User(id), Action: action, Resource: resource, Payload: payload}))
		a.rec.Record(ctx, &id, action, resource, nil, payload, nil)
	}
}

func (a *alarms) run() {
	a.Helper()
	_, err := a.scan.Scan(context.Background())
	a.must(err)
}

// raised scans and lists the alarms of organization a as "rule person count".
func (a *alarms) raised() []string {
	a.Helper()
	a.run()
	out := []string{}
	for _, it := range a.call(200, "admin", "a/reader", "GET", "alerts", nil)["items"].([]any) {
		it := it.(obj)
		out = append(out, fmt.Sprint(it["rule"], " ", it["actor"].(obj)["name"], " ", it["event_count"]))
	}
	return out
}

func (a *alarms) expect(when string, want ...string) {
	a.Helper()
	if got := a.raised(); !slices.Equal(got, want) {
		a.Errorf("%s: alarms = %q, want %q", when, got, want)
	}
}

// TestAlertRules is the done condition of TMS-86: records of the audit log
// raise the alarm of their rule, and one less does not.
func TestAlertRules(t *testing.T) {
	a := newAlarms(t)
	a.did("agent", "work.audit.read", 49, nil)
	a.did("agent", "work.roles.granted", 10, nil)
	a.did("agent", "work.projects.member_set", 9, nil)
	a.did("agent", "work.tasks.deleted", 1, obj{"tasks": 12})
	a.did("agent", "work.tasks.comment_deleted", 7, nil)
	a.did("sales", "work.roles.granted", 5, nil) // somebody else
	a.did("agent", "work.roles.revoked", 30, nil)
	a.expect("one short")

	a.did("agent", "work.audit.read", 1, nil)
	a.did("agent", "work.projects.customer_invited", 1, nil)
	a.did("agent", "work.channels.message_deleted", 1, nil)
	a.did("sales", "work.audit.exported", 1, nil)
	want := []string{"mass_delete agent 20", "mass_grant agent 20", "audit_read agent 50", "audit_export sales 1"}
	a.expect("the threshold", want...)
	a.expect("scanned again", want...)

	// An open alarm grows and tells nobody again; a reviewed one does not grow.
	a.did("sales", "work.audit.exported", 1, nil)
	a.did("sales", "work.subject_requests.downloaded", 1, nil)
	want[3] = "audit_export sales 3"
	a.expect("more of the same", want...)
	first := a.call(200, "admin", "a/reader", "GET", "alerts", nil)["items"].([]any)[3].(obj)
	done := a.call(200, "admin", "a/reader", "POST", "alerts/"+first["uuid"].(string)+"/acknowledge", nil)
	if by, _ := done["acknowledged_by"].(obj); done["acknowledged_at"] == nil || by["uuid"] != a.users["admin"].Uuid.String() {
		t.Errorf("acknowledged = %v", done)
	}
	a.call(200, "boss", "a/reader", "POST", "alerts/"+first["uuid"].(string)+"/acknowledge", nil) // nothing left to do
	a.did("sales", "work.audit.exported", 1, nil)
	a.expect("after the review", append([]string{"audit_export sales 1"}, want...)...)
	for status, n := range map[string]float64{"open": 4, "acknowledged": 1} {
		if got := a.call(200, "admin", "a/reader", "GET", "alerts?status="+status, nil)["total"]; got != n {
			t.Errorf("%s = %v, want %v", status, got, n)
		}
	}

	rows, err := a.pool.Query(context.Background(), "SELECT event_name FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.alert%' ORDER BY id", a.a.ID)
	a.must(err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	a.must(err)
	r := events.WorkAlertRaised
	if !slices.Equal(names, []string{r, r, r, r, events.WorkAlertAcknowledged, r}) {
		t.Errorf("events = %v", names)
	}
	// The end of the fixture checks the chain and compares with activity_events.
}

func TestAlertRuleSettings(t *testing.T) {
	a := newAlarms(t)
	set := func(rule string, enabled bool, threshold, window int) obj {
		return a.call(200, "admin", "a/reader", "PUT", "alert-rules/"+rule, obj{"enabled": enabled, "threshold": threshold, "window_minutes": window})
	}
	items := a.call(200, "admin", "a/reader", "GET", "alert-rules", nil)["items"].([]any)
	if last := items[len(items)-1].(obj); len(items) != 5 || last["rule"] != "broken_chain" || last["enabled"] != true || last["threshold"] != nil {
		t.Errorf("rules = %v", items)
	}

	set("audit_export", false, 1, 10)
	set("mass_delete", true, 3, 5)
	set("mass_delete", true, 3, 5) // changes nothing, so it is not on record twice
	a.did("agent", "work.audit.exported", 5, nil)
	a.did("agent", "work.tasks.attachment_deleted", 3, nil)
	a.expect("changed rules", "mass_delete agent 3")
	items = a.call(200, "admin", "a/reader", "GET", "alert-rules", nil)["items"].([]any)
	if r := items[3].(obj); r["rule"] != "mass_delete" || r["threshold"] != 3.0 || r["window_minutes"] != 5.0 || r["default_threshold"] != 20.0 {
		t.Errorf("mass_delete = %v", r)
	}
	if r := a.call(200, "admin", "b/reader", "GET", "alert-rules", nil)["items"].([]any)[3].(obj); r["threshold"] != 20.0 {
		t.Errorf("in another organization = %v", r)
	}
	var n int
	a.must(a.pool.QueryRow(context.Background(), "SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.alert_rules.updated'", a.a.ID).Scan(&n))
	if n != 2 {
		t.Errorf("%d changes on record, want 2", n)
	}

	good := obj{"enabled": true, "threshold": 3, "window_minutes": 5}
	a.call(404, "admin", "a/reader", "PUT", "alert-rules/broken_chain", good)
	a.call(404, "admin", "a/reader", "PUT", "alert-rules/nothing", good)
	for want, in := range map[string]obj{
		"enabled required":       {"threshold": 3, "window_minutes": 5},
		"threshold invalid":      {"enabled": true, "threshold": 0, "window_minutes": 5},
		"window_minutes invalid": {"enabled": true, "threshold": 3, "window_minutes": 1441},
	} {
		if got := field(t, a.call(400, "admin", "a/reader", "PUT", "alert-rules/mass_grant", in)); got != want {
			t.Errorf("%v = %s, want %s", in, got, want)
		}
	}
}

func TestAlertAccess(t *testing.T) {
	a := newAlarms(t)
	a.did("agent", "work.audit.exported", 1, nil)
	a.expect("raised", "audit_export agent 1")
	id := a.call(200, "admin", "a/reader", "GET", "alerts", nil)["items"].([]any)[0].(obj)["uuid"].(string)
	rule := obj{"enabled": false, "threshold": 1, "window_minutes": 1}

	// Both permissions are needed.
	for _, org := range []string{"a/admin", "a/auditor"} {
		a.call(403, "agent", org, "GET", "alerts", nil)
		a.call(403, "agent", org, "GET", "alert-rules", nil)
		a.call(403, "agent", org, "POST", "alerts/"+id+"/acknowledge", nil)
		a.call(403, "agent", org, "PUT", "alert-rules/mass_grant", rule)
	}
	// Support staff may look but not change a rule; nobody can without step-up.
	a.call(200, "agent", "a/support", "GET", "alerts", nil)
	a.call(403, "agent", "a/support", "PUT", "alert-rules/mass_grant", rule)
	a.stepped = false
	if e := a.call(403, "admin", "a/reader", "PUT", "alert-rules/mass_grant", rule); e["code"] != "STEP_UP_REQUIRED" {
		t.Errorf("without step-up = %v", e)
	}
	// Another organization sees and reviews nothing.
	if n := a.call(200, "admin", "b/reader", "GET", "alerts", nil)["total"]; n != 0.0 {
		t.Errorf("in another organization = %v", n)
	}
	a.call(404, "admin", "b/reader", "POST", "alerts/"+id+"/acknowledge", nil)
	a.call(400, "admin", "a/reader", "GET", "alerts?status=x", nil)

	// The name goes when the person is anonymized (TMS-83), as in the log.
	actor := func() obj {
		return a.call(200, "admin", "a/reader", "GET", "alerts", nil)["items"].([]any)[0].(obj)["actor"].(obj)
	}
	if got := actor(); got["email"] != a.users["agent"].Email {
		t.Errorf("before = %v", got)
	}
	_, err := a.pool.Exec(context.Background(), "INSERT INTO work_departures (organization_id, user_id, anonymized_at) VALUES ($1, $2, now()) ON CONFLICT (organization_id, user_id) DO UPDATE SET left_at = NULL, anonymized_at = now()", a.a.ID, a.users["agent"].ID)
	a.must(err)
	if got := actor(); got["email"] != "" || got["name"] != "Silinmiş kullanıcı" || got["surname"] != "" {
		t.Errorf("after = %v", got)
	}
}

// The members who may read the audit log hear of an alarm.
func TestAlertRecipients(t *testing.T) {
	a := newAlarms(t)
	ctx := context.Background()
	// SCIM members are agents, who may not read it. boss is an admin.
	for _, sql := range []string{
		`UPDATE organization_members SET role_id = (SELECT id FROM roles WHERE slug = 'admin' AND scope = 'tenant' AND organization_id IS NULL) WHERE organization_id = $1 AND user_id = $2`,
		`INSERT INTO organization_member_roles (organization_id, member_id, role_id) SELECT organization_id, id, role_id FROM organization_members WHERE organization_id = $1 AND user_id = $2 ON CONFLICT DO NOTHING`,
	} {
		_, err := a.pool.Exec(ctx, sql, a.a.ID, a.users["boss"].ID)
		a.must(err)
	}
	a.did("agent", "work.audit.exported", 1, nil)
	a.expect("raised", "audit_export agent 1")
	id := uuid.MustParse(a.call(200, "admin", "a/reader", "GET", "alerts", nil)["items"].([]any)[0].(obj)["uuid"].(string))
	info, err := notifications.DBLookup{Q: a.q}.Alert(ctx, a.a.ID, id)
	a.must(err)
	if info.Rule != "audit_export" || info.UserID == nil || *info.UserID != a.users["agent"].ID || info.Count != 1 || info.At.IsZero() || !slices.Equal(info.ReaderIDs, []int64{a.users["boss"].ID}) {
		t.Errorf("notice = %+v", info)
	}
	if _, err := (notifications.DBLookup{Q: a.q}).Alert(ctx, a.b.ID, id); err != pgx.ErrNoRows {
		t.Errorf("in another organization = %v", err)
	}
}

// An organization deleted after the scan has listed it is left out.
func TestAlertDeletedOrganization(t *testing.T) {
	pool, q := auditPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var org int64
	must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Alarm') RETURNING id", "alarm-"+uuid.NewString()[:8]).Scan(&org))
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM organizations WHERE id = $1", org) })
	must(audit.Append(ctx, q, org, audit.Entry{Action: "work.test", Resource: "work.test"}))

	tx, err := pool.Begin(ctx)
	must(err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	var pid int32
	must(tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid))
	_, err = tx.Exec(ctx, "DELETE FROM organizations WHERE id = $1", org)
	must(err)
	done := make(chan error, 1)
	go func() {
		_, err := usecase.NewAlertScan(pool, q, activity.NewRecorder(q, nil)).Scan(ctx)
		done <- err
	}()
	// The scan has the organization in its list and waits for the deletion.
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		must(pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))", pid).Scan(&waiting))
	}
	must(tx.Commit(ctx))
	must(<-done)
}

// A log that was changed raises an alarm once for each place, also when it can
// take no more records.
func TestAlertBrokenChain(t *testing.T) {
	pool, q := auditPool(t)
	ctx := context.Background()
	reviewer, err := q.CreateUser(ctx, db.CreateUserParams{Email: "alarm-" + uuid.NewString()[:8] + "@example.test", PasswordHash: "x", Name: "Alarm", Surname: "C", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", reviewer.ID) })
	scan := usecase.NewAlertScan(pool, q, activity.NewRecorder(q, nil))
	alerts := usecase.NewAlerts(pool, q)
	exec := func(org int64, sql string) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, fmt.Sprintf(`ALTER TABLE work_audit_heads DISABLE TRIGGER USER; ALTER TABLE work_audit_events DISABLE TRIGGER USER;
				%s;
				ALTER TABLE work_audit_heads ENABLE TRIGGER USER; ALTER TABLE work_audit_events ENABLE TRIGGER USER`, fmt.Sprintf(sql, org)))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		sql    string
		broken int64
		logged bool
	}{
		"changed record":  {"UPDATE work_audit_events SET payload = '{\"n\": 2}' WHERE organization_id = %d AND seq = 2", 2, true},
		"missing head":    {"DELETE FROM work_audit_heads WHERE organization_id = %d", 1, false},
		"everything gone": {"DELETE FROM work_audit_events WHERE organization_id = %[1]d; DELETE FROM work_audit_heads WHERE organization_id = %[1]d", 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			var org int64
			if err := pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Alarm') RETURNING id", "alarm-"+uuid.NewString()[:8]).Scan(&org); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				for _, sql := range []string{"DELETE FROM outbox_events WHERE organization_id = $1", "DELETE FROM activity_events WHERE organization_id = $1", "DELETE FROM organizations WHERE id = $1"} {
					_, _ = pool.Exec(ctx, sql, org)
				}
			})
			for range 3 {
				if err := audit.Append(ctx, q, org, audit.Entry{Action: "work.test", Resource: "work.test"}); err != nil {
					t.Fatal(err)
				}
			}
			check := func(when string, want int) []model.Alert {
				t.Helper()
				if _, err := scan.Scan(ctx); err != nil {
					t.Fatal(err)
				}
				if _, err := scan.Verify(ctx); err != nil {
					t.Fatal(err)
				}
				items, _, err := alerts.List(ctx, org, nil, 10, 0)
				if err != nil || len(items) != want {
					t.Fatalf("%s: alarms = %+v, %v; want %d", when, items, err, want)
				}
				return items
			}
			check("intact", 0)
			exec(org, tc.sql)
			got := check("broken", 1)[0]
			if got.Rule != model.AlertBrokenChain || got.BrokenSeq == nil || *got.BrokenSeq != tc.broken || got.Actor != nil {
				t.Errorf("alarm = %+v, want broken at %d", got, tc.broken)
			}
			var events, records int
			if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.alert.raised'),
				(SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.alerts.raised')`, org).Scan(&events, &records); err != nil {
				t.Fatal(err)
			}
			if events != 1 || (records == 1) != tc.logged {
				t.Errorf("%d events, %d records; logged should be %v", events, records, tc.logged)
			}
			if _, changed, err := alerts.Acknowledge(ctx, org, reviewer.ID, got.UUID); err != nil || !changed {
				t.Errorf("acknowledge = %v, %v", changed, err)
			}
			check("reviewed", 1) // the same place raises no second alarm
		})
	}
}
