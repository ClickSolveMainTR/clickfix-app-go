package work_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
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
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/reqid"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// checkAudit compares, when the test ends, the append-only log of an
// organization with activity_events, which the handlers write separately. Call
// it after the test registered its own cleanup. direct are the actions the test
// takes on the use case itself, which no handler sees. Only the append-only log
// names open break-glass access (TMS-13).
func checkAudit(t *testing.T, org int64, direct ...string) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		list := func(sql string) []string {
			rows, err := pool.Query(ctx, sql, org)
			if err != nil {
				t.Fatal(err)
			}
			out, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(out)
			return out
		}
		old := list(`SELECT concat_ws(' ', action, resource, resource_uuid, actor_user_id, payload) FROM activity_events WHERE organization_id = $1 AND action LIKE 'work.%'`)
		got := list(`SELECT concat_ws(' ', action, resource, resource_uuid, CASE actor_type WHEN 'user' THEN actor_id END, payload - 'break_glass_uuid') FROM work_audit_events WHERE organization_id = $1`)
		times := func(rows []string, row string) (n int) {
			for _, r := range rows {
				if r == row {
					n++
				}
			}
			return n
		}
		all := len(got)
		for _, action := range direct {
			i := slices.IndexFunc(got, func(row string) bool {
				return strings.HasPrefix(row, action+" ") && times(got, row) > times(old, row)
			})
			if i >= 0 {
				got = slices.Delete(got, i, i+1)
			}
		}
		if len(old) == 0 || !slices.Equal(got, old) {
			t.Errorf("audit log:\n%s\nactivity_events:\n%s", strings.Join(got, "\n"), strings.Join(old, "\n"))
		}
		for _, row := range list(`SELECT concat_ws(' ', actor_type, action) FROM work_audit_events WHERE organization_id = $1`) {
			kind, action, _ := strings.Cut(row, " ")
			want := "user"
			switch {
			case strings.HasSuffix(action, "expired"), action == "work.subject_requests.completed", action == "work.subject_requests.cancelled", action == model.AlertResource+".raised", action == model.RequestResource+".received", action == model.RequestResource+".waiting", action == model.AccessReviewResource+".created":
				want = "system"
			case strings.HasSuffix(action, "customer_joined"), strings.HasSuffix(action, ".signed_in"), strings.HasSuffix(action, ".signed_out"):
				want = "customer"
			case action == model.PortalResource+".created" && kind == "customer":
				want = kind // opened by accepting an invitation
			case action == model.PrivacyResource+".read" && kind == "customer":
				want = kind // read in the portal
			}
			if kind != want {
				t.Errorf("actor of %s = %s, want %s", action, kind, want)
			}
		}
		if v, err := db.New(pool).VerifyWorkAudit(ctx, org); err != nil || v.BrokenSeq != 0 || v.Checked != int64(all) || v.HeadSeq != v.Checked {
			t.Errorf("verify = %+v, %v", v, err)
		}
	})
}

// auditOrg is an organization number of its own: the log has no foreign key.
func auditOrg() int64 { return time.Now().UnixNano() }

func auditPool(t *testing.T) (*pgxpool.Pool, *db.Queries) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, db.New(pool)
}

func TestAuditIsAppendOnly(t *testing.T) {
	pool, q := auditPool(t)
	ctx, org := context.Background(), auditOrg()
	for range 5 {
		if err := audit.Append(ctx, q, org, audit.Entry{Actor: audit.System(), Action: "work.test", Resource: "work.test", Payload: map[string]any{"n": 1}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{
		"UPDATE work_audit_events SET action = 'x' WHERE organization_id = $1",
		"DELETE FROM work_audit_events WHERE organization_id = $1",
		"UPDATE work_audit_heads SET seq = 1 WHERE organization_id = $1",
		"UPDATE work_audit_heads SET hash = '' WHERE organization_id = $1",
		"DELETE FROM work_audit_heads WHERE organization_id = $1",
		"TRUNCATE work_audit_events",
		"TRUNCATE work_audit_heads",
	} {
		args := []any{org}
		if !strings.Contains(sql, "$1") {
			args = nil
		}
		_, err := pool.Exec(ctx, sql, args...)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Message != "WORK_AUDIT_APPEND_ONLY" {
			t.Errorf("%s: %v", sql, err)
		}
	}
	if v, err := q.VerifyWorkAudit(ctx, org); err != nil || v != (db.VerifyWorkAuditRow{Checked: 5, HeadSeq: 5}) {
		t.Fatalf("verify = %+v, %v", v, err)
	}

	// Somebody who can switch the triggers off is found by the chain.
	for sql, broken := range map[string]int64{
		"UPDATE work_audit_events SET payload = '{\"n\": 2}' WHERE organization_id = $1 AND seq = 3":                      3,
		"UPDATE work_audit_events SET created_at = created_at - interval '1 hour' WHERE organization_id = $1 AND seq = 1": 1,
		"DELETE FROM work_audit_events WHERE organization_id = $1 AND seq = 2":                                            2,
		"DELETE FROM work_audit_events WHERE organization_id = $1 AND seq > 3":                                            4,
		"DELETE FROM work_audit_events WHERE organization_id = $1":                                                        1,
		"DELETE FROM work_audit_heads WHERE organization_id = $1":                                                         1,
		"UPDATE work_audit_heads SET hash = '' WHERE organization_id = $1":                                                5,
		// A row changed together with its own hash breaks the next one.
		"WITH c AS (SELECT e.id, jsonb_populate_record(e, '{\"action\": \"x\"}') AS r FROM work_audit_events e WHERE organization_id = $1 AND seq = 2) UPDATE work_audit_events e SET action = 'x', hash = work_audit_hash(c.r) FROM c WHERE c.id = e.id": 3,
	} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, table := range []string{"work_audit_heads", "work_audit_events"} {
			if _, err := tx.Exec(ctx, "ALTER TABLE "+table+" DISABLE TRIGGER USER"); err != nil {
				t.Fatal(err)
			}
		}
		tag, err := tx.Exec(ctx, sql, org)
		if err != nil || tag.RowsAffected() == 0 {
			t.Fatalf("%s: %v, %v", sql, tag, err)
		}
		if v, err := q.WithTx(tx).VerifyWorkAudit(ctx, org); err != nil || v.BrokenSeq != broken {
			t.Errorf("%s: verify = %+v, %v; want broken at %d", sql, v, err, broken)
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// Without its head the chain takes no more records, and Verify still answers.
func TestAuditMissingHead(t *testing.T) {
	pool, q := auditPool(t)
	ctx, org := context.Background(), auditOrg()
	entry := audit.Entry{Actor: audit.System(), Action: "work.test", Resource: "work.test"}
	if err := audit.Append(ctx, q, org, entry); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, fmt.Sprintf("ALTER TABLE work_audit_heads DISABLE TRIGGER USER; DELETE FROM work_audit_heads WHERE organization_id = %d; ALTER TABLE work_audit_heads ENABLE TRIGGER USER", org))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := audit.Append(ctx, q, org, entry); err == nil {
		t.Error("a second chain was started")
	}
	v, err := usecase.NewAudit(pool, q).Verify(ctx, org, 1)
	if err != nil || v.Valid || v.BrokenSeq == nil || *v.BrokenSeq != 1 {
		t.Errorf("verify = %+v, %v", v, err)
	}
}

func TestAuditConcurrentWriters(t *testing.T) {
	pool, q := auditPool(t)
	ctx, org := context.Background(), auditOrg()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				if err := audit.Append(ctx, q.WithTx(tx), org, audit.Entry{Actor: audit.User(int64(i + 1)), Action: "work.test", Resource: "work.test"}); err != nil {
					return err
				}
				if i%4 == 0 {
					return errRollback
				}
				return nil
			})
			if err != nil && !errors.Is(err, errRollback) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if v, err := q.VerifyWorkAudit(ctx, org); err != nil || v != (db.VerifyWorkAuditRow{Checked: 15, HeadSeq: 15}) {
		t.Fatalf("verify = %+v, %v", v, err)
	}
}

var errRollback = errors.New("rollback")

func TestAuditEntry(t *testing.T) {
	_, q := auditPool(t)
	org, impersonator, resource := auditOrg(), uuid.New(), uuid.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("User-Agent", "ClickFixMobile/1.2 (ios)")
	ctx := audit.WithClient(req).Context()
	ctx = reqid.With(ctx, "req-1")
	ctx = authctx.WithPrincipal(ctx, authctx.Principal{ImpersonatorUserID: &impersonator})
	ctx = orgctx.WithScope(ctx, orgctx.Scope{ID: org, Support: true})
	if err := audit.Append(ctx, q, org, audit.Entry{
		Actor: audit.Agent(7), Action: "work.test", Resource: "work.test", ResourceUUID: resource,
		Payload: map[string]any{"email": "a@b.c", "phone": "1", "nested": map[string]any{"owner_email": "a@b.c", "role": "viewer"}},
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := q.ListWorkAuditEvents(ctx, db.ListWorkAuditEventsParams{OrganizationID: org, LimitCount: 5})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	r := rows[0]
	if r.ActorType != "agent" || r.Client != audit.ClientMobile || r.RequestID != "req-1" || !r.ViaSupport ||
		uuid.UUID(r.ImpersonatorUserUuid.Bytes) != impersonator || uuid.UUID(r.ResourceUuid.Bytes) != resource || string(r.Payload) != `{"nested": {"role": "viewer"}}` {
		t.Errorf("row = %+v, payload %s", r, r.Payload)
	}
}

// A change whose record cannot be written does not happen.
func TestAuditFailureUndoesTheChange(t *testing.T) {
	pool, q := auditPool(t)
	ctx, suffix := context.Background(), uuid.NewString()[:8]
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var org int64
	must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Audit') RETURNING id", "audit-"+suffix).Scan(&org))
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", org) })
	contact, err := q.InsertContact(ctx, db.InsertContactParams{OrganizationID: org, Name: "C", CustomFields: []byte("{}")})
	must(err)
	email := "audit-" + suffix + "@example.test"
	portal := usecase.NewPortal(pool, q, nil, nil)
	in := model.PortalAccountInput{ContactUUID: contact.Uuid, Email: &email}
	trigger := "work_audit_test_" + suffix
	_, err = pool.Exec(ctx, fmt.Sprintf("CREATE TRIGGER %s BEFORE INSERT ON work_audit_events FOR EACH ROW WHEN (NEW.organization_id = %d) EXECUTE FUNCTION work_audit_guard()", trigger, org))
	must(err)
	_, failed := portal.Create(ctx, org, 0, in)
	_, err = pool.Exec(ctx, "DROP TRIGGER "+trigger+" ON work_audit_events")
	must(err)
	if failed == nil {
		t.Fatal("created without a record")
	}
	var n int
	must(pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM work_portal_accounts WHERE organization_id = $1) + (SELECT count(*) FROM outbox_events WHERE organization_id = $1) + (SELECT count(*) FROM work_audit_events WHERE organization_id = $1)", org).Scan(&n))
	if n != 0 {
		t.Errorf("%d rows left behind", n)
	}
}

func TestAuditRoutes(t *testing.T) {
	pool, q := auditPool(t)
	ctx, suffix := context.Background(), uuid.NewString()[:8]
	u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "audit-" + suffix + "@example.test", PasswordHash: "x", Name: "Ada", Surname: "A", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID) })
	a, b, off := auditOrg(), auditOrg()+1, auditOrg()+2
	scopes := orgResolver{}
	for set, perms := range map[string][]string{
		"both": {rbac.PermTenantWorkAdmin, rbac.PermTenantAuditRead}, "admin": {rbac.PermTenantWorkAdmin}, "audit": {rbac.PermTenantAuditRead},
	} {
		for name, id := range map[string]int64{"a": a, "b": b, "off": off} {
			scopes[name+"/"+set] = orgctx.Scope{ID: id, Status: orgctx.StatusActive, Permissions: perms}
		}
	}
	project := uuid.New()
	for range 3 {
		if err := audit.Append(ctx, q, a, audit.Entry{Actor: audit.User(u.ID), Action: "work.projects.member_set", Resource: model.Resource, ResourceUUID: project, Payload: map[string]any{"role": authz.Viewer}}); err != nil {
			t.Fatal(err)
		}
	}
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{a: true, b: true}})
	work.RegisterAuditRoutes(mux, svc, handler.NewAudit(usecase.NewAudit(pool, q)), tokens, userLoader{u.Uuid: u.ID}, scopes)
	token, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: u.Uuid})
	call := func(want int, org, path string, out any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/work/audit"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s in %s = %d, want %d: %s", path, org, rr.Code, want, rr.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{out}); err != nil {
				t.Fatal(err)
			}
		}
	}
	type page struct {
		Items []model.AuditEvent
		Total int64
	}
	for _, path := range []string{"", "/verify"} {
		call(403, "a/admin", path, nil)
		call(403, "a/audit", path, nil)
		call(404, "off/both", path, nil)
	}
	call(400, "a/both", "?max_seq=0", nil)

	var p page
	call(200, "a/both", "?limit=2", &p)
	if p.Total != 3 || len(p.Items) != 2 || p.Items[0].Seq != 3 || p.Items[0].Actor.Name != "Ada" || *p.Items[0].Actor.UUID != u.Uuid ||
		*p.Items[0].ResourceUUID != project || p.Items[0].Payload["role"] != authz.Viewer || len(p.Items[0].Hash) != 64 {
		t.Fatalf("page = %+v", p)
	}
	p = page{}
	call(200, "a/both", "?limit=2&offset=2&max_seq=3", &p) // reading added a record; the page does not move
	if p.Total != 3 || len(p.Items) != 1 || p.Items[0].Seq != 1 {
		t.Fatalf("second page = %+v", p)
	}
	var v model.AuditVerification
	call(200, "a/both", "/verify", &v)
	if !v.Valid || v.Checked != 5 || v.HeadSeq != 5 || v.BrokenSeq != nil {
		t.Fatalf("verify = %+v", v)
	}
	p = page{}
	call(200, "a/both", "", &p)
	if p.Total != 6 || p.Items[0].Action != "work.audit.verified" || p.Items[1].Action != "work.audit.read" || p.Items[1].Client != audit.ClientWeb || p.Items[1].Payload["max_seq"] != 3.0 {
		t.Fatalf("reads = %+v", p)
	}
	// The other organization sees nothing of it.
	p = page{}
	call(200, "b/both", "", &p)
	if p.Total != 0 || len(p.Items) != 0 {
		t.Fatalf("other organization = %+v", p)
	}
}

// Filters, facets and the CSV export (TMS-81).
func TestAuditFiltersAndExport(t *testing.T) {
	pool, q := auditPool(t)
	ctx, suffix := context.Background(), uuid.NewString()[:8]
	user := func(name string) db.User {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "A", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID) })
		return u
	}
	ada, eve := user("Ada"), user("=Eve")
	a, b, off := auditOrg(), auditOrg()+1, auditOrg()+2
	scopes := orgResolver{}
	for set, perms := range map[string][]string{
		"all": {rbac.PermTenantWorkAdmin, rbac.PermTenantAuditRead, rbac.PermTenantAuditExport}, "read": {rbac.PermTenantWorkAdmin, rbac.PermTenantAuditRead},
		"export": {rbac.PermTenantWorkAdmin, rbac.PermTenantAuditExport}, "audit": {rbac.PermTenantAuditRead, rbac.PermTenantAuditExport},
	} {
		for name, id := range map[string]int64{"a": a, "b": b, "off": off} {
			scopes[name+"/"+set] = orgctx.Scope{ID: id, Slug: "acme", Status: orgctx.StatusActive, Permissions: perms}
		}
	}
	add := func(org int64, actor audit.Actor, resource, verb string) {
		t.Helper()
		if err := audit.Append(ctx, q, org, audit.Entry{Actor: actor, Action: resource + "." + verb, Resource: resource, Payload: map[string]any{"role": "viewer"}}); err != nil {
			t.Fatal(err)
		}
	}
	add(a, audit.User(ada.ID), "work.projects", "created") // 1
	add(a, audit.User(eve.ID), "work.projects", "updated") // 2
	add(a, audit.User(ada.ID), "work.tasks", "created")    // 3
	add(a, audit.Agent(ada.ID), "work.tasks", "updated")   // 4: an agent with the number of a user
	add(b, audit.User(ada.ID), "work.roles", "granted")

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{a: true, b: true}})
	work.RegisterAuditRoutes(mux, svc, handler.NewAudit(usecase.NewAudit(pool, q)), tokens, userLoader{ada.Uuid: ada.ID}, scopes)
	token, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: ada.Uuid})
	call := func(want int, org, path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/work/audit"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s in %s = %d, want %d: %s", path, org, rr.Code, want, rr.Body.String())
		}
		return rr
	}
	decode := func(rr *httptest.ResponseRecorder, out any) {
		t.Helper()
		if err := json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{out}); err != nil {
			t.Fatal(err)
		}
	}
	var at time.Time // when record 3 was written
	if err := pool.QueryRow(ctx, "SELECT created_at FROM work_audit_events WHERE organization_id = $1 AND seq = 3", a).Scan(&at); err != nil {
		t.Fatal(err)
	}
	moment := at.UTC().Format(time.RFC3339Nano)

	// Refused requests leave no record.
	for _, query := range []string{
		"actor=x", "resource=ada@example.test", "resource=tenant.members", "resource=work.Ada+Lovelace", "action=work.tasks.created,x",
		"resource=" + strings.Repeat("work.tasks,", 101) + "work.tasks", "from=yesterday", "to=2026-13-01", "from=2026-01-02&to=2026-01-01",
		"from=" + moment + "&to=" + moment, "hide_reads=maybe", "max_seq=0", "page=2",
	} {
		call(400, "a/all", "?"+query)
		call(400, "a/all", "/export?"+query)
	}
	for _, path := range []string{"/facets", "/export"} {
		call(403, "a/export", path)
		call(403, "a/audit", path)
		call(404, "off/all", path)
	}
	call(403, "a/read", "/export")
	if v, err := q.VerifyWorkAudit(ctx, a); err != nil || v != (db.VerifyWorkAuditRow{Checked: 4, HeadSeq: 4}) {
		t.Fatalf("refused requests were recorded: %+v, %v", v, err)
	}

	for query, want := range map[string][]int64{
		"":                           {4, 3, 2, 1},
		"actor=" + ada.Uuid.String(): {3, 1},
		"actor=" + uuid.NewString():  {},
		"actor=" + ada.Uuid.String() + "," + eve.Uuid.String(): {3, 2, 1},
		"resource=work.projects":                               {2, 1},
		"resource=work.projects,work.tasks":                    {4, 3, 2, 1},
		"action=work.tasks.created,work.projects.updated":      {3, 2},
		"from=" + moment:                                       {4, 3},
		"to=" + moment:                                         {2, 1},
		"from=" + at.UTC().Format(time.DateOnly) + "&to=" + at.UTC().Format(time.DateOnly): {4, 3, 2, 1},
		"to=2020-01-01":                 {},
		"max_seq=3&resource=work.tasks": {3},
		"actor=" + ada.Uuid.String() + "&action=work.tasks.created&from=" + moment: {3},
	} {
		var p struct {
			Items []model.AuditEvent
			Total int64
		}
		decode(call(200, "a/read", "?hide_reads=true&"+query), &p)
		got := []int64{}
		for _, e := range p.Items {
			got = append(got, e.Seq)
		}
		if !slices.Equal(got, want) || p.Total != int64(len(want)) {
			t.Errorf("%q = %v (total %d), want %v", query, got, p.Total, want)
		}
	}

	// The applied filters are on record.
	var last map[string]any
	lastRecord := func(action string) {
		t.Helper()
		var got string
		last = nil
		if err := pool.QueryRow(ctx, "SELECT action, payload FROM work_audit_events WHERE organization_id = $1 ORDER BY seq DESC LIMIT 1", a).Scan(&got, &last); err != nil || got != action {
			t.Fatalf("last record = %s, %v; want %s", got, err, action)
		}
	}
	call(200, "a/read", "?resource=work.tasks&action=work.tasks.created&actor="+ada.Uuid.String()+"&from="+moment+"&to=2100-01-01&hide_reads=true")
	lastRecord("work.audit.read")
	if fmt.Sprint(last["actor_uuids"], last["resources"], last["actions"]) != "["+ada.Uuid.String()+"] [work.tasks] [work.tasks.created]" ||
		last["from"] != at.UTC().Format(time.RFC3339) || last["to"] != "2100-01-02T00:00:00Z" || last["hide_reads"] != true {
		t.Errorf("payload of the read = %v", last)
	}

	rr := call(200, "a/all", "/export?resource=work.projects")
	if rr.Header().Get("Content-Type") != "text/csv; charset=utf-8" || !strings.HasPrefix(rr.Header().Get("Content-Disposition"), `attachment; filename="work-audit-acme-`) {
		t.Errorf("headers = %v", rr.Header())
	}
	body, found := strings.CutPrefix(rr.Body.String(), "\xEF\xBB\xBF")
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || !found || len(rows) != 3 {
		t.Fatalf("csv = %q, %v", rr.Body.String(), err)
	}
	column := func(row int, name string) string { return rows[row][slices.Index(rows[0], name)] }
	if column(1, "seq") != "2" || column(1, "actor_name") != "'=Eve A" || column(1, "actor_email") != "'"+eve.Email || column(2, "seq") != "1" ||
		column(2, "actor_name") != "Ada A" || column(2, "action") != "work.projects.created" || column(2, "payload") != `{"role":"viewer"}` || len(column(2, "hash")) != 64 {
		t.Errorf("csv = %v", rows)
	}
	lastRecord("work.audit.exported")
	if fmt.Sprint(last["resources"]) != "[work.projects]" || last["limit"] != float64(usecase.MaxAuditExport) {
		t.Errorf("payload of the export = %v", last)
	}

	// Another organization sees only its own.
	var facets struct{ Items []model.AuditFacet }
	decode(call(200, "b/all", "/facets"), &facets)
	if len(facets.Items) != 1 || facets.Items[0].Resource != "work.roles" || !slices.Equal(facets.Items[0].Actions, []string{"work.roles.granted"}) {
		t.Errorf("facets of the other organization = %+v", facets)
	}
	if body := call(200, "b/all", "/export").Body.String(); strings.Count(body, "\n") != 2 || strings.Contains(body, "work.projects") {
		t.Errorf("csv of the other organization = %s", body)
	}
	facets.Items = nil
	decode(call(200, "a/read", "/facets"), &facets)
	if len(facets.Items) != 3 || facets.Items[1].Resource != "work.projects" || !slices.Equal(facets.Items[1].Actions, []string{"work.projects.created", "work.projects.updated"}) {
		t.Errorf("facets = %+v", facets)
	}
	if v, err := q.VerifyWorkAudit(ctx, a); err != nil || v.BrokenSeq != 0 {
		t.Errorf("verify = %+v, %v", v, err)
	}
}
