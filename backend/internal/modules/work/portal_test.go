package work_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	notifmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ratelimit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// portalMail keeps the sign-in codes instead of mailing them.
type portalMail struct{ sent []notifmodel.EnqueueInput }

func (m *portalMail) Enqueue(_ context.Context, in notifmodel.EnqueueInput) ([]notifmodel.Notification, error) {
	m.sent = append(m.sent, in)
	return nil, nil
}

func (m *portalMail) code() string { return m.sent[len(m.sent)-1].TemplateVars["code"] }

func TestPortalRoutes(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool, err := pgxpool.New(ctx, dsn)
	must(err)
	defer pool.Close()
	q := db.New(pool)
	suffix := uuid.NewString()[:8]
	scopes, ids := orgResolver{}, userLoader{}
	orgs := map[string]orgctx.Scope{}
	for _, name := range []string{"a", "b", "off"} {
		sc := orgctx.Scope{Slug: "portal-" + name + "-" + suffix, Name: "Portal " + name, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember}
		must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, $2) RETURNING id, uuid", sc.Slug, sc.Name).Scan(&sc.ID, &sc.UUID))
		orgs[name] = sc
		for set, perms := range map[string][]string{
			"admin":  {rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin, rbac.PermTenantContactsRead},
			"member": {rbac.PermTenantWorkAccess, rbac.PermTenantContactsRead},
			"blind":  {rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin},
		} {
			sc.Permissions = perms
			scopes[name+"/"+set] = sc
		}
	}
	a, b := orgs["a"], orgs["b"]
	staff, err := q.CreateUser(ctx, db.CreateUserParams{Email: "portal-staff-" + suffix + "@example.test", PasswordHash: "x", Name: "Staff", Surname: "P", Status: "active"})
	must(err)
	ids[staff.Uuid] = staff.ID
	t.Cleanup(func() {
		bg := context.Background()
		for _, sc := range orgs {
			_, _ = pool.Exec(bg, "DELETE FROM outbox_events WHERE organization_id = $1", sc.ID)
			_, _ = pool.Exec(bg, "DELETE FROM activity_events WHERE organization_id = $1", sc.ID)
			_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = $1", sc.ID)
		}
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = $1", staff.ID)
	})
	checkAudit(t, a.ID, "work.portal_accounts.signed_in")
	contact := func(org int64, name, email string) db.Contact {
		t.Helper()
		c, err := q.InsertContact(ctx, db.InsertContactParams{OrganizationID: org, Name: name, Email: pgtype.Text{String: email, Valid: email != ""}, CustomFields: []byte(`{}`)})
		must(err)
		return c
	}
	ayse, mehmet, silent := contact(a.ID, "Ayşe", "Ayse@Example.test"), contact(a.ID, "Mehmet", "mehmet@example.test"), contact(a.ID, "Adressiz", "")
	foreign := contact(b.ID, "Yabancı", "ayse@example.test")

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	staffToken, _, err := tokens.IssueAccess(jwt.AccessInput{UserID: staff.Uuid})
	must(err)
	box := &portalMail{}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{a.ID: true, b.ID: true}})
	rec := activity.NewRecorder(q, nil)
	portal := usecase.NewPortal(pool, q, box, nil)
	work.RegisterPortalRoutes(mux, svc, handler.NewPortal(portal, rec, ratelimit.New(nil, "test")), tokens, ids, scopes)
	// The rest of the module's panel, to try a portal token on.
	work.RegisterRoutes(mux, svc, nil, tokens, ids, scopes)
	access, err := authz.New(pool, q, nil, "test")
	must(err)
	work.RegisterProjectRoutes(mux, svc, handler.NewProjects(usecase.NewProjects(pool, q, access, access), rec), tokens, ids, scopes)

	send := func(want int, method, path, auth, org, body string) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if org != "" {
			req.Header.Set(orgctx.HeaderName, org)
		}
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Errorf("%s %s = %d, want %d: %s", method, path, rr.Code, want, rr.Body.String())
		}
		return rr.Body.Bytes()
	}
	const accounts, get, post, patch, del = "/v1/work/portal-accounts", http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete
	panel := func(want int, org, method, path, body string) []byte {
		t.Helper()
		return send(want, method, path, "Bearer "+staffToken, org, body)
	}
	at := func(org, path string) string { return "/v1/work/portal/" + orgs[org].Slug + path }
	create := func(want int, org, body string) model.PortalAccount {
		t.Helper()
		var out struct{ Data model.PortalAccount }
		must(json.Unmarshal(panel(want, org, post, accounts, body), &out))
		return out.Data
	}
	login := func(org, email string) string {
		t.Helper()
		send(202, post, at(org, "/auth/code"), "", "", `{"email":"`+email+`"}`)
		var out struct{ Data model.PortalSession }
		must(json.Unmarshal(send(200, post, at(org, "/auth/verify"), "", "", `{"email":"`+email+`","code":"`+box.code()+`"}`), &out))
		if out.Data.Token == "" {
			t.Fatal("no session token")
		}
		return "Portal " + out.Data.Token
	}
	me := func(want int, org, auth string) model.PortalMe {
		t.Helper()
		var out struct{ Data model.PortalMe }
		must(json.Unmarshal(send(want, get, at(org, "/me"), auth, "", ""), &out))
		return out.Data
	}

	// Only work admins who may read contacts open accounts, and only for a
	// contact of their own organization.
	forAyse := `{"contact_uuid":"` + ayse.Uuid.String() + `"}`
	create(403, "a/member", forAyse)
	create(403, "a/blind", forAyse)
	panel(403, "a/member", get, accounts, "")
	create(404, "off/admin", forAyse)
	create(404, "b/admin", forAyse)
	create(404, "a/admin", `{"contact_uuid":"`+foreign.Uuid.String()+`"}`)
	create(400, "a/admin", `{"contact_uuid":"`+silent.Uuid.String()+`"}`)
	create(400, "a/admin", `{"contact_uuid":"`+ayse.Uuid.String()+`","role":"manager"}`)
	acc := create(201, "a/admin", forAyse)
	if acc.Email != "ayse@example.test" || acc.Role != "own" || acc.Status != "active" || acc.Contact.UUID != ayse.Uuid || acc.LastLoginAt != nil {
		t.Fatalf("account = %+v", acc)
	}
	create(409, "a/admin", forAyse)
	create(409, "a/admin", `{"contact_uuid":"`+mehmet.Uuid.String()+`","email":"AYSE@example.test"}`)
	other := create(201, "b/admin", `{"contact_uuid":"`+foreign.Uuid.String()+`","role":"all"}`)

	// No sign-up: an unknown address gets the same answer and no code.
	unknown := send(202, post, at("a", "/auth/code"), "", "", `{"email":"nobody@example.test"}`)
	if len(box.sent) != 0 {
		t.Fatal("a code was sent to an unknown address")
	}
	known := send(202, post, at("a", "/auth/code"), "", "", `{"email":" Ayse@example.test "}`)
	if len(box.sent) != 1 || *box.sent[0].Recipient != "ayse@example.test" || box.sent[0].TemplateCode != "work.portal_login_code" || box.sent[0].TenantID != nil {
		t.Fatalf("sent = %+v", box.sent)
	}
	data := func(raw []byte) string {
		var out struct{ Data json.RawMessage }
		must(json.Unmarshal(raw, &out))
		return string(out.Data)
	}
	if data(unknown) != data(known) {
		t.Errorf("answers differ: %s / %s", unknown, known)
	}
	send(400, post, at("a", "/auth/code"), "", "", `{"email":"x"}`)
	send(404, post, at("off", "/auth/code"), "", "", `{"email":"ayse@example.test"}`)
	send(404, post, "/v1/work/portal/none-"+suffix+"/auth/code", "", "", `{"email":"ayse@example.test"}`)

	// The code of one organization's portal does not open another's, and works
	// once.
	verify := func(want int, org, code string) {
		t.Helper()
		send(want, post, at(org, "/auth/verify"), "", "", `{"email":"ayse@example.test","code":"`+code+`"}`)
	}
	verify(400, "b", box.code())
	session := login("a", "ayse@example.test")
	verify(400, "a", box.code())
	if got := me(200, "a", session); got.Name != "Ayşe" || got.Role != "own" || got.Email != "ayse@example.test" || got.Organization.Slug != a.Slug {
		t.Errorf("me = %+v", got)
	}

	// The customer is in the portal only: the token opens no panel route under
	// any scheme, and no other organization's portal. A user's token does not
	// open the portal.
	raw := strings.TrimPrefix(session, "Portal ")
	for _, path := range []string{"/v1/work", "/v1/work/projects", accounts} {
		for _, auth := range []string{session, "Bearer " + raw} {
			send(401, get, path, auth, "a/admin", "")
		}
	}
	me(401, "b", session)
	me(401, "a", "Bearer "+raw)
	me(401, "a", "Bearer "+staffToken)
	me(401, "a", "Portal "+staffToken)
	me(401, "a", "")

	// Five wrong tries burn the code, parallel ones too.
	send(202, post, at("a", "/auth/code"), "", "", `{"email":"ayse@example.test"}`)
	wrong := "000000"
	if box.code() == wrong {
		wrong = "111111"
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { verify(400, "a", wrong) })
	}
	wg.Wait()
	verify(400, "a", box.code())
	// So does time.
	send(202, post, at("a", "/auth/code"), "", "", `{"email":"ayse@example.test"}`)
	_, err = pool.Exec(ctx, "UPDATE work_portal_codes SET expires_at = NOW() - INTERVAL '1 second' WHERE organization_id = $1", a.ID)
	must(err)
	verify(400, "a", box.code())
	// Parallel use of the right code opens one session.
	send(202, post, at("a", "/auth/code"), "", "", `{"email":"ayse@example.test"}`)
	var mu sync.Mutex
	opened := 0
	for range 4 {
		wg.Go(func() {
			if _, err := portal.Verify(ctx, a, "ayse@example.test", box.code()); err == nil {
				mu.Lock()
				opened++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if opened != 1 {
		t.Errorf("one code opened %d sessions", opened)
	}

	// A contact's address may change without moving the account.
	_, err = pool.Exec(ctx, "UPDATE contacts SET email = 'attacker@example.test' WHERE id = $1", ayse.ID)
	must(err)
	sent := len(box.sent)
	send(202, post, at("a", "/auth/code"), "", "", `{"email":"attacker@example.test"}`)
	if len(box.sent) != sent {
		t.Error("the contact's new address got a code")
	}

	// Role and status reach open sessions at once.
	one := accounts + "/" + acc.UUID.String()
	panel(200, "a/admin", patch, one, `{"role":"all"}`)
	panel(200, "a/admin", patch, one, `{"role":"all"}`)
	if got := me(200, "a", session); got.Role != "all" {
		t.Errorf("role = %q", got.Role)
	}
	panel(400, "a/admin", patch, one, `{"status":"gone"}`)
	panel(403, "a/member", patch, one, `{"role":"own"}`)
	panel(404, "b/admin", patch, one, `{"role":"own"}`)
	panel(404, "b/admin", del, one, "")
	send(200, post, at("a", "/auth/logout"), session, "", "")
	me(401, "a", session)
	session = login("a", "ayse@example.test")
	panel(200, "a/admin", patch, one, `{"status":"disabled"}`)
	me(401, "a", session)
	sent = len(box.sent)
	send(202, post, at("a", "/auth/code"), "", "", `{"email":"ayse@example.test"}`)
	if len(box.sent) != sent {
		t.Error("a disabled account got a code")
	}
	panel(200, "a/admin", patch, one, `{"status":"active"}`)
	me(401, "a", session)

	// A blocked contact and a suspended organization are out.
	session = login("a", "ayse@example.test")
	_, err = pool.Exec(ctx, "UPDATE contacts SET blocked = TRUE WHERE id = $1", ayse.ID)
	must(err)
	me(401, "a", session)
	_, err = pool.Exec(ctx, "UPDATE contacts SET blocked = FALSE WHERE id = $1", ayse.ID)
	must(err)
	me(200, "a", session)
	_, err = pool.Exec(ctx, "UPDATE organizations SET status = 'suspended' WHERE id = $1", a.ID)
	must(err)
	me(404, "a", session)
	_, err = pool.Exec(ctx, "UPDATE organizations SET status = 'active' WHERE id = $1", a.ID)
	must(err)

	// A merge takes the account along, unless the survivor has its own.
	merge := func(from, into db.Contact) {
		t.Helper()
		must(convrepository.New(pool, q).InTx(ctx, func(ctx context.Context, tx *convrepository.Tx) error {
			_, err := tx.MergeContacts(ctx, a.ID, from.ID, into.ID)
			return err
		}))
	}
	merge(ayse, silent)
	if got := me(200, "a", session); got.Name != "Adressiz" && got.Name != "Ayşe" {
		t.Errorf("after merge = %+v", got)
	}
	create(201, "a/admin", `{"contact_uuid":"`+mehmet.Uuid.String()+`"}`)
	merge(silent, mehmet)
	me(401, "a", session)
	list := func(query string) (out struct {
		Data struct {
			Items []model.PortalAccount
			Total int
		}
	}) {
		t.Helper()
		must(json.Unmarshal(panel(200, "a/admin", get, accounts+query, ""), &out))
		return out
	}
	if got := list("?q=MEHMET&contact=" + mehmet.Uuid.String()); got.Data.Total != 1 || len(got.Data.Items) != 1 || got.Data.Items[0].Email != "mehmet@example.test" {
		t.Errorf("list = %+v", got.Data)
	}
	if got := list(""); got.Data.Total != 1 {
		t.Errorf("the merged contact's account is left: %+v", got.Data)
	}

	// Deleting the contact ends the account; its address is free again.
	session = login("a", "mehmet@example.test")
	_, err = q.SoftDeleteContact(ctx, db.SoftDeleteContactParams{OrganizationID: a.ID, ID: mehmet.ID})
	must(err)
	me(401, "a", session)
	again := create(201, "a/admin", `{"contact_uuid":"`+contact(a.ID, "Mehmet", "mehmet@example.test").Uuid.String()+`"}`)
	session = login("a", "mehmet@example.test")
	panel(200, "a/admin", del, accounts+"/"+again.UUID.String(), "")
	me(401, "a", session)

	// The other organization's account never changed.
	if got := me(200, "b", login("b", "ayse@example.test")); got.Role != other.Role || got.Name != "Yabancı" {
		t.Errorf("other organization = %+v", got)
	}

	names := func(sql string) []string {
		t.Helper()
		rows, err := pool.Query(ctx, sql, a.ID)
		must(err)
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		must(err)
		return out
	}
	c, u, d := "created", "updated", "deleted"
	want := []string{c, u, u, u, c, c, d}
	if got := names("SELECT replace(event_name, 'work.portal_account.', '') FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.portal_account.%' ORDER BY id"); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if got := names("SELECT replace(action, 'work.portal_accounts.', '') FROM activity_events WHERE organization_id = $1 AND action LIKE 'work.portal_accounts.%' AND action NOT LIKE '%.signed_%' ORDER BY id"); !slices.Equal(got, want) {
		t.Errorf("audit = %v, want %v", got, want)
	}
	if got := names("SELECT action FROM activity_events WHERE organization_id = $1 AND action = 'work.portal_accounts.signed_in'"); len(got) != 5 {
		t.Errorf("sign-ins in the audit = %d, want 5", len(got))
	}
}
