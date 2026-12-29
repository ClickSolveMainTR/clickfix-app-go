package work_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ratelimit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestPrivacyRoutes(t *testing.T) {
	pool, q := auditPool(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		must(err)
	}
	suffix := uuid.NewString()[:8]
	scopes, ids := orgResolver{}, userLoader{}
	orgs := map[string]orgctx.Scope{}
	for _, name := range []string{"a", "b", "off"} {
		sc := orgctx.Scope{Slug: "privacy-" + name + "-" + suffix, Name: "Privacy " + name, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember}
		must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, $2) RETURNING id, uuid", sc.Slug, sc.Name).Scan(&sc.ID, &sc.UUID))
		orgs[name] = sc
		for set, perms := range map[string][]string{
			"admin":  {rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin, rbac.PermTenantContactsRead},
			"blind":  {rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin},
			"member": {rbac.PermTenantWorkAccess},
			"none":   {},
		} {
			sc.Permissions = perms
			scopes[name+"/"+set] = sc
		}
		sc.Permissions, sc.Support = []string{rbac.PermTenantWorkAccess}, true
		scopes[name+"/support"] = sc
	}
	a := orgs["a"]
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	users, bearer := map[string]db.User{}, map[string]string{}
	for _, name := range []string{"admin", "ali", "guest"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "privacy-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "P", Status: "active"})
		must(err)
		token, _, err := tokens.IssueAccess(jwt.AccessInput{UserID: u.Uuid})
		must(err)
		users[name], ids[u.Uuid], bearer[name] = u, u.ID, "Bearer "+token
	}
	t.Cleanup(func() {
		bg := context.Background()
		for _, sc := range orgs {
			_, _ = pool.Exec(bg, "DELETE FROM outbox_events WHERE organization_id = $1", sc.ID)
			_, _ = pool.Exec(bg, "DELETE FROM activity_events WHERE organization_id = $1", sc.ID)
			_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = $1", sc.ID)
		}
		for _, u := range users {
			_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = $1", u.ID)
		}
	})
	checkAudit(t, a.ID, "work.portal_accounts.signed_in", "work.portal_accounts.signed_in")

	// admin and ali may open the module; guest is a member who may not.
	for _, u := range users {
		must(q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: a.ID, UserID: u.ID}))
	}
	exec("DELETE FROM organization_member_roles WHERE organization_id = $1", a.ID)
	exec(`INSERT INTO organization_member_roles (organization_id, member_id, role_id)
		SELECT om.organization_id, om.id, r.id FROM organization_members om
		JOIN roles r ON r.scope = 'tenant' AND r.organization_id IS NULL AND r.slug = 'owner'
		WHERE om.organization_id = $1 AND om.user_id <> $2`, a.ID, users["guest"].ID)

	box := &portalMail{}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{a.ID: true, orgs["b"].ID: true}})
	rec := activity.NewRecorder(q, nil)
	portalSvc := usecase.NewPortal(pool, q, box, nil)
	portal := handler.NewPortal(portalSvc, rec, ratelimit.New(nil, "test"))
	privacy := usecase.NewPrivacy(pool, q)
	work.RegisterPortalRoutes(mux, svc, portal, tokens, ids, scopes)
	work.RegisterPrivacyRoutes(mux, svc, handler.NewPrivacy(privacy, rec), portal, tokens, ids, scopes)

	send := func(want int, method, path, auth, org, body string, out any) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", auth)
		if org != "" {
			req.Header.Set(orgctx.HeaderName, org)
		}
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s as %s = %d, want %d: %s", method, path, org, rr.Code, want, rr.Body.String())
		}
		if out != nil {
			must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{out}))
		}
		return rr.Body.String()
	}
	const notices, own, get, post = "/v1/work/privacy/notices", "/v1/work/privacy/notice", http.MethodGet, http.MethodPost
	publish := func(want int, org, audience, title string) (n model.PrivacyNotice) {
		t.Helper()
		send(want, post, notices, bearer["admin"], org, `{"audience":"`+audience+`","title":"`+title+`","body":"Metin"}`, &n)
		return n
	}
	current := func(user, org string) (o model.OwnPrivacyNotice) {
		t.Helper()
		send(200, get, own, bearer[user], org, "", &o)
		return o
	}
	read := func(want int, user, org string, id uuid.UUID) string {
		t.Helper()
		return send(want, post, notices+"/"+id.String()+"/read", bearer[user], org, "", nil)
	}
	people := func(id uuid.UUID, status string) []string {
		t.Helper()
		var page struct {
			Items []model.PrivacyPerson
			Total int
		}
		send(200, get, notices+"/"+id.String()+"/reads?status="+status, bearer["admin"], "a/admin", "", &page)
		names := []string{}
		for _, p := range page.Items {
			if (p.ReadAt != nil) != (status == "read") {
				t.Errorf("%s: read_at = %v", status, p.ReadAt)
			}
			names = append(names, p.Name)
		}
		slices.Sort(names)
		if page.Total != len(names) {
			t.Errorf("total = %d, want %d", page.Total, len(names))
		}
		return names
	}
	same := func(what string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", what, got, want)
		}
	}

	// Without a notice nobody is asked.
	if o := current("ali", "a/member"); o.Notice != nil || o.MustRead {
		t.Errorf("no notice yet: %+v", o)
	}

	// Only work admins manage notices, and only where the module is on.
	for _, org := range []string{"a/member", "a/none"} {
		publish(403, org, "employee", "V1")
		send(403, get, notices+"?audience=employee", bearer["admin"], org, "", nil)
		send(403, get, "/v1/work/privacy/inventory", bearer["admin"], org, "", nil)
	}
	send(403, get, own, bearer["ali"], "a/none", "", nil)
	publish(404, "off/admin", "employee", "V1")
	publish(400, "a/admin", "everybody", "V1")
	publish(400, "a/admin", "employee", "  ")
	publish(400, "a/admin", "employee", strings.Repeat("x", 201))
	send(400, get, notices, bearer["admin"], "a/admin", "", nil)

	v1 := publish(201, "a/admin", "employee", "V1")
	if v1.Version != 1 {
		t.Errorf("version = %d", v1.Version)
	}
	send(403, get, notices+"/"+v1.UUID.String()+"/reads?status=read", bearer["admin"], "a/member", "", nil)
	send(400, get, notices+"/"+v1.UUID.String()+"/reads", bearer["admin"], "a/admin", "", nil)
	same("unread", people(v1.UUID, "unread"), "admin P", "ali P")

	// Another organization sees nothing of it.
	if o := current("ali", "b/member"); o.Notice != nil {
		t.Errorf("notice of another organization: %+v", o)
	}
	read(404, "ali", "b/member", v1.UUID)
	send(404, get, notices+"/"+v1.UUID.String()+"/reads?status=read", bearer["admin"], "b/admin", "", nil)

	// Nobody reads it for somebody else.
	if o := current("ali", "a/support"); o.Notice == nil || o.MustRead {
		t.Errorf("support session: %+v", o)
	}
	if body := read(403, "ali", "a/support", v1.UUID); !strings.Contains(body, "PRIVACY_NOTICE_ON_BEHALF") {
		t.Error(body)
	}
	admin := users["admin"].Uuid
	asAli := authctx.WithPrincipal(ctx, authctx.Principal{UserID: users["ali"].Uuid, UserInternal: users["ali"].ID, ImpersonatorUserID: &admin})
	if _, _, err := privacy.Read(asAli, a, usecase.EmployeeReader(users["ali"].ID), v1.UUID); err != model.ErrPrivacyOnBehalf {
		t.Errorf("impersonator read: %v", err)
	}
	if o, err := privacy.Current(asAli, a, usecase.EmployeeReader(users["ali"].ID)); err != nil || o.MustRead {
		t.Errorf("impersonator is asked: %+v %v", o, err)
	}

	// The record of reading; the first one counts.
	if o := current("ali", "a/member"); !o.MustRead || o.ReadAt != nil || o.Notice.UUID != v1.UUID {
		t.Errorf("before reading: %+v", o)
	}
	read(200, "ali", "a/member", v1.UUID)
	first := current("ali", "a/member")
	if first.MustRead || first.ReadAt == nil {
		t.Fatalf("after reading: %+v", first)
	}
	read(200, "ali", "a/member", v1.UUID)
	if again := current("ali", "a/member"); !again.ReadAt.Equal(*first.ReadAt) {
		t.Errorf("read_at moved from %v to %v", first.ReadAt, again.ReadAt)
	}
	if o := current("admin", "a/admin"); !o.MustRead {
		t.Error("one user's reading counts for another")
	}
	same("read", people(v1.UUID, "read"), "ali P")
	same("unread", people(v1.UUID, "unread"), "admin P")

	// A new version asks again, and the old one can no longer be confirmed.
	v2 := publish(201, "a/admin", "employee", "V2")
	if o := current("ali", "a/member"); v2.Version != 2 || !o.MustRead || o.Notice.UUID != v2.UUID {
		t.Errorf("after version 2: %+v", o)
	}
	if body := read(409, "admin", "a/admin", v1.UUID); !strings.Contains(body, "PRIVACY_NOTICE_SUPERSEDED") {
		t.Error(body)
	}
	var list struct{ Items []model.PrivacyNoticeStats }
	send(200, get, notices+"?audience=employee", bearer["admin"], "a/admin", "", &list)
	if len(list.Items) != 2 || list.Items[0].Version != 2 || list.Items[0].ReadCount != 0 || list.Items[0].UnreadCount != 2 || list.Items[1].ReadCount != 1 || list.Items[1].UnreadCount != 0 {
		t.Errorf("list = %+v", list.Items)
	}

	// The record outlives the membership.
	exec("DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", a.ID, users["ali"].ID)
	same("read after leaving", people(v1.UUID, "read"), "ali P")
	same("unread after leaving", people(v2.UUID, "unread"), "admin P")

	// Customers: their own notice, in the portal only.
	contact := func(name string) db.Contact {
		t.Helper()
		c, err := q.InsertContact(ctx, db.InsertContactParams{OrganizationID: a.ID, Name: name, Email: pgtype.Text{String: strings.ToLower(name) + "@example.test", Valid: true}, CustomFields: []byte(`{}`)})
		must(err)
		send(201, post, "/v1/work/portal-accounts", bearer["admin"], "a/admin", `{"contact_uuid":"`+c.Uuid.String()+`"}`, nil)
		return c
	}
	login := func(email string) string {
		t.Helper()
		must(portalSvc.RequestCode(ctx, a, email))
		s, err := portalSvc.Verify(ctx, a, email, box.code())
		must(err)
		return "Portal " + s.Token
	}
	at := func(org, path string) string { return "/v1/work/portal/" + orgs[org].Slug + path }
	ayse, mehmet := contact("Ayse"), contact("Mehmet")
	ayseAuth, mehmetAuth := login("ayse@example.test"), login("mehmet@example.test")
	var o model.OwnPrivacyNotice
	send(200, get, at("a", "/privacy-notice"), ayseAuth, "", "", &o)
	if o.Notice != nil || o.MustRead {
		t.Errorf("the customer sees the notice of employees: %+v", o)
	}
	send(404, post, at("a", "/privacy-notices/"+v2.UUID.String()+"/read"), ayseAuth, "", "", nil)
	c1 := publish(201, "a/admin", "customer", "C1")
	if c1.Version != 1 {
		t.Errorf("the audiences share versions: %d", c1.Version)
	}
	read(404, "admin", "a/admin", c1.UUID)
	readC1 := at("a", "/privacy-notices/"+c1.UUID.String()+"/read")
	send(401, post, readC1, bearer["admin"], "a/admin", "", nil)
	send(401, get, own, ayseAuth, "a/admin", "", nil)
	send(401, get, at("b", "/privacy-notice"), ayseAuth, "", "", nil)
	send(200, get, at("a", "/privacy-notice"), ayseAuth, "", "", &o)
	if o.Notice == nil || !o.MustRead {
		t.Errorf("customer before reading: %+v", o)
	}
	same("customers unread", people(c1.UUID, "unread"), "Ayse", "Mehmet")
	send(200, post, readC1, ayseAuth, "", "", &o)
	if o.MustRead || o.ReadAt == nil {
		t.Errorf("customer after reading: %+v", o)
	}
	send(200, post, readC1, mehmetAuth, "", "", nil)
	same("customers read", people(c1.UUID, "read"), "Ayse", "Mehmet")
	send(403, get, notices+"/"+c1.UUID.String()+"/reads?status=read", bearer["admin"], "a/blind", "", nil)

	// A merge keeps one record, the earlier one.
	exec("UPDATE work_privacy_reads SET read_at = '2026-01-01Z' WHERE organization_id = $1 AND contact_id = $2", a.ID, ayse.ID)
	must(convrepository.New(pool, q).InTx(ctx, func(ctx context.Context, tx *convrepository.Tx) error {
		_, err := tx.MergeContacts(ctx, a.ID, ayse.ID, mehmet.ID)
		return err
	}))
	same("after merge", people(c1.UUID, "read"), "Mehmet")
	send(200, get, at("a", "/privacy-notice"), mehmetAuth, "", "", &o)
	if o.ReadAt == nil || o.ReadAt.Year() != 2026 || o.ReadAt.YearDay() != 1 {
		t.Errorf("read_at after merge = %v", o.ReadAt)
	}

	// Parallel publications get versions of their own; parallel reading, one record.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := privacy.Publish(ctx, orgs["b"].ID, users["admin"].ID, model.PrivacyNoticeInput{Audience: "employee", Title: "P", Body: "P"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	latest, err := privacy.Current(ctx, orgs["b"], usecase.EmployeeReader(users["admin"].ID))
	must(err)
	if latest.Notice.Version != 4 {
		t.Errorf("version = %d, want 4", latest.Notice.Version)
	}
	var mu sync.Mutex
	firsts := 0
	for range 4 {
		wg.Go(func() {
			_, first, err := privacy.Read(ctx, orgs["b"], usecase.EmployeeReader(users["admin"].ID), latest.Notice.UUID)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if first {
				firsts++
			}
		})
	}
	wg.Wait()
	if firsts != 1 {
		t.Errorf("%d first readings", firsts)
	}
	var published, readEvents, withActor int
	must(pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE event_name = 'work.privacy_notice.published'), count(*) FILTER (WHERE event_name = 'work.privacy_notice.read'),
		count(*) FILTER (WHERE event_name = 'work.privacy_notice.read' AND payload->>'actor_user_id' IS NOT NULL) FROM outbox_events WHERE organization_id = $1`, a.ID).Scan(&published, &readEvents, &withActor))
	if published != 3 || readEvents != 3 || withActor != 1 {
		t.Errorf("events: %d published, %d read, %d with an actor", published, readEvents, withActor)
	}
}

// TestPrivacyInventoryIsComplete fails when a table of the module is not in
// the inventory, or a column that points to a person is missing from it.
func TestPrivacyInventoryIsComplete(t *testing.T) {
	pool, _ := auditPool(t)
	ctx := context.Background()
	list := func(sql string, args ...any) []string {
		t.Helper()
		rows, err := pool.Query(ctx, sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	inv := usecase.PrivacyInventory()
	known := map[string][]string{}
	for _, name := range inv.WithoutPersonalData {
		known[name] = nil
	}
	for _, it := range inv.Items {
		if _, twice := known[it.Table]; twice {
			t.Errorf("%s is listed twice", it.Table)
		}
		known[it.Table] = it.Columns
	}
	tables := list(`SELECT table_name::text FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name LIKE 'work\_%'`)
	for _, name := range tables {
		if _, ok := known[name]; !ok {
			t.Errorf("%s is missing from usecase/privacy_inventory.go", name)
		}
	}
	for name, columns := range known {
		have := list(`SELECT column_name::text FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1`, name)
		if len(have) == 0 {
			t.Errorf("there is no table %s", name)
		}
		for _, c := range columns {
			if !slices.Contains(have, c) {
				t.Errorf("there is no column %s.%s", name, c)
			}
		}
		for _, c := range list(`SELECT DISTINCT a.attname::text FROM pg_constraint k
			JOIN pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = ANY(k.conkey) AND a.attname <> 'organization_id'
			WHERE k.contype = 'f' AND k.conrelid = to_regclass($1)
			  AND k.confrelid IN ('users'::regclass, 'contacts'::regclass, 'organization_members'::regclass, 'work_portal_accounts'::regclass)`, name) {
			if !slices.Contains(columns, c) {
				t.Errorf("%s.%s points to a person and is not in the inventory", name, c)
			}
		}
	}
}
