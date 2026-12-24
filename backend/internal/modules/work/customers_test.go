package work_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ratelimit"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// inviteLimit refuses invitations when closed.
type inviteLimit struct{ closed bool }

func (l *inviteLimit) Allow(context.Context, string, string, int, time.Duration) (bool, time.Duration) {
	return !l.closed, 0
}

// TestProjectCustomers covers TMS-45 over HTTP: who invites, the link, what
// accepting opens, expiry, renewal, withdrawal and isolation.
func TestProjectCustomers(t *testing.T) {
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
	t.Cleanup(pool.Close)
	q := db.New(pool)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		must(err)
	}
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		must(pool.QueryRow(ctx, sql, args...).Scan(&n))
		return n
	}
	suffix := uuid.NewString()[:8]
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"owner", "member"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "cust-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: "Selin", Surname: name, Status: "active"})
		must(err)
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, slugs, orgIDs := map[string]int64{}, map[string]string{}, []int64{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Cust " + name + suffix, OwnerUserID: users["owner"].ID})
		must(err)
		_, err = orgSvc.AddMember(ctx, o.UUID, users["member"].Uuid, "agent")
		must(err)
		orgs[name], slugs[name], orgIDs = o.ID, o.Slug, append(orgIDs, o.ID)
	}
	t.Cleanup(func() {
		for _, stmt := range []string{"DELETE FROM outbox_events WHERE organization_id = ANY($1)", "DELETE FROM activity_events WHERE organization_id = ANY($1)", "DELETE FROM organizations WHERE id = ANY($1)"} {
			if _, err := pool.Exec(ctx, stmt, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	checkAudit(t, orgs["a"], "work.projects.customer_joined", "work.portal_accounts.created")
	project := func(org, key string) db.WorkProject {
		t.Helper()
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs[org], Name: "Dep " + key, AiEnabled: true})
		must(err)
		p, err := q.CreateWorkProject(ctx, db.CreateWorkProjectParams{OrganizationID: orgs[org], OwnerDepartmentID: d.ID, Key: key, Name: "Proje " + key, Privacy: "internal"})
		must(err)
		return p
	}
	one, two, foreign := project("a", "ONE"), project("a", "TWO"), project("b", "FOR")

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	access, err := authz.New(pool, q, nil, "test")
	must(err)
	box, limit := &portalMail{}, &inviteLimit{}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: true, orgs["b"]: true}})
	rec, limiter := activity.NewRecorder(q, nil), ratelimit.New(nil, "test")
	customers := usecase.NewCustomers(usecase.NewProjects(pool, q, access, access), box, limit, "https://app.example.test/", nil)
	portal := handler.NewPortal(usecase.NewPortal(pool, q, box, nil), rec, limiter)
	resolver := projectResolver{orgs: orgs}
	work.RegisterPortalRoutes(mux, svc, portal, tokens, ids, resolver)
	work.RegisterCustomerRoutes(mux, svc, handler.NewCustomers(customers, rec, limiter), portal, tokens, ids, resolver)

	send := func(want int, as, org, method, path, body string, out any) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if as != "" {
			token, _, err := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
			must(err)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set(orgctx.HeaderName, org)
		}
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Errorf("%s %s = %d, want %d: %s", method, path, rr.Code, want, rr.Body.String())
		}
		if out != nil {
			must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{out}))
		}
		return rr.Body.String()
	}
	const get, post, del = http.MethodGet, http.MethodPost, http.MethodDelete
	at := func(p db.WorkProject) string { return "/v1/work/projects/" + p.Uuid.String() + "/customers" }
	invite := func(want int, as, org string, p db.WorkProject, body string) (c model.ProjectCustomer) {
		t.Helper()
		send(want, as, org, post, at(p), body, &c)
		return c
	}
	list := func(p db.WorkProject) (page struct {
		Items []model.ProjectCustomer
		Total int
	}) {
		t.Helper()
		send(200, "owner", "a", get, at(p), "", &page)
		return page
	}
	// token is the one in the last mailed link.
	token := func() string {
		t.Helper()
		link := box.sent[len(box.sent)-1].TemplateVars["link"]
		raw, ok := strings.CutPrefix(link, "https://app.example.test/portal/a/invite/")
		if !ok {
			t.Fatalf("link = %q", link)
		}
		return raw
	}
	link := func(org, token string) string {
		return "/v1/work/portal/" + slugs[org] + "/invitations/" + token
	}
	preview := func(want int, token string) (inv model.PortalInvitation) {
		t.Helper()
		send(want, "", "", get, link("a", token), "", &inv)
		return inv
	}
	accept := func(want int, token, name string) string {
		t.Helper()
		return send(want, "", "", post, link("a", token)+"/accept", `{"name":"`+name+`"}`, nil)
	}
	// The portal routes read the organization by its slug.
	orgs[slugs["a"]], orgs[slugs["b"]] = orgs["a"], orgs["b"]

	// Only project managers invite and see the addresses.
	const ayse = `{"email":" Ayse@Musteri.test ","role":"all"}`
	send(401, "", "", get, at(one), "", nil)
	send(403, "member", "a", get, at(one), "", nil)
	invite(403, "member", "a", one, ayse)
	invite(404, "owner", "a", foreign, ayse)
	invite(400, "owner", "a", one, `{"email":"x"}`)
	invite(400, "owner", "a", one, `{"email":"a@b.test","role":"manager"}`)
	limit.closed = true
	invite(429, "owner", "a", one, ayse)
	limit.closed = false
	if len(box.sent) != 0 {
		t.Fatalf("refused invitations were mailed: %d", len(box.sent))
	}
	c := invite(201, "owner", "a", one, ayse)
	if c.Email != "ayse@musteri.test" || c.Role != "all" || c.Status != "pending" || time.Until(c.ExpiresAt) < 6*24*time.Hour || time.Until(c.ExpiresAt) > 7*24*time.Hour {
		t.Fatalf("customer = %+v", c)
	}
	invite(409, "owner", "a", one, ayse)

	// A temporary manager sees the customers but gives nobody lasting access.
	temporary := authz.Tuple{Object: authz.Object{Type: authz.TypeProject, ID: one.ID}, Relation: authz.Manager, Subject: authz.User(users["member"].ID)}
	_, err = access.Grant(ctx, q, orgs["a"], temporary, authz.Window{StartsAt: time.Now().Add(-time.Hour), ExpiresAt: time.Now().Add(time.Hour)})
	must(err)
	send(200, "member", "a", get, at(one), "", nil)
	invite(403, "member", "a", one, `{"email":"yeni@musteri.test"}`)
	send(403, "member", "a", post, at(one)+"/"+c.UUID.String()+"/resend", "", nil)
	must(access.Write(ctx, q, orgs["a"], nil, []authz.Tuple{temporary}))
	if len(box.sent) != 1 {
		t.Fatalf("mails = %d, want 1", len(box.sent))
	}
	mail := box.sent[0]
	if *mail.Recipient != "ayse@musteri.test" || mail.TemplateCode != "work.portal_invitation" || mail.TenantID != nil || mail.TemplateVars["inviter"] != "Selin owner" || mail.TemplateVars["project"] != "Proje ONE" {
		t.Errorf("mail = %+v", mail)
	}

	// The link shows what it is for and is not used up by looking. It works in
	// its own organization's portal only.
	first := token()
	if n := count("SELECT count(*) FROM work_project_customers WHERE token_hash = $1", first); n != 0 {
		t.Error("the token is stored in the clear")
	}
	for range 2 {
		if inv := preview(200, first); inv.Project != "Proje ONE" || inv.Status != "pending" || inv.HasAccount || strings.Contains(inv.EmailMasked, "ayse") {
			t.Errorf("preview = %+v", inv)
		}
	}
	preview(404, "nope")
	send(404, "", "", get, link("b", first), "", nil)
	send(404, "", "", post, link("b", first)+"/accept", `{"name":"Ayşe"}`, nil)

	// A new link ends the old one.
	resend := func(want int, p db.WorkProject, id uuid.UUID) {
		t.Helper()
		send(want, "owner", "a", post, at(p)+"/"+id.String()+"/resend", "", nil)
	}
	send(403, "member", "a", post, at(one)+"/"+c.UUID.String()+"/resend", "", nil)
	resend(404, two, c.UUID)
	resend(200, one, c.UUID)
	accept(404, first, "Ayşe")
	second := token()

	// Expired links open nothing until they are sent again.
	exec("UPDATE work_project_customers SET expires_at = NOW() - INTERVAL '1 second' WHERE uuid = $1", c.UUID)
	if inv := preview(200, second); inv.Status != "expired" {
		t.Errorf("status = %q", inv.Status)
	}
	if body := accept(409, second, "Ayşe"); !strings.Contains(body, "INVITATION_EXPIRED") {
		t.Error(body)
	}
	if got := list(one); got.Total != 1 || got.Items[0].Status != "expired" {
		t.Errorf("list = %+v", got)
	}
	if n := count("SELECT count(*) FROM work_portal_accounts WHERE organization_id = $1", orgs["a"]); n != 0 {
		t.Fatalf("an expired link opened %d accounts", n)
	}
	resend(200, one, c.UUID)

	// Someone typed the address into the widget: the account must not go to
	// that contact.
	widget, err := q.InsertContact(ctx, db.InsertContactParams{OrganizationID: orgs["a"], Name: "Ziyaretçi", Email: pgtype.Text{String: "ayse@musteri.test", Valid: true}, CustomFields: []byte(`{}`)})
	must(err)
	exec("INSERT INTO contact_identities (organization_id, contact_id, channel_type, external_id) VALUES ($1, $2, 'widget', $3)", orgs["a"], widget.ID, "v-"+suffix)

	// One link opens one account, also when used in parallel.
	accept(400, token(), " ")
	var wg sync.WaitGroup
	var mu sync.Mutex
	opened := 0
	scope := orgctx.Scope{ID: orgs["a"], Slug: slugs["a"]}
	raw := token()
	for range 4 {
		wg.Go(func() {
			if _, err := customers.Accept(ctx, scope, raw, model.AcceptInvitationInput{Name: "Ayşe Kaya"}); err == nil {
				mu.Lock()
				opened++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if opened != 1 {
		t.Fatalf("one link was accepted %d times", opened)
	}
	if body := accept(409, raw, "Ayşe"); !strings.Contains(body, "INVITATION_USED") {
		t.Error(body)
	}
	if inv := preview(200, raw); inv.Status != "accepted" || !inv.HasAccount {
		t.Errorf("preview = %+v", inv)
	}
	if got := list(one); got.Total != 1 || got.Items[0].Status != "active" || got.Items[0].Name != "Ayşe Kaya" || got.Items[0].Role != "all" || got.Items[0].AcceptedAt == nil {
		t.Errorf("list = %+v", got)
	}
	// The project's role does not widen the account.
	var role string
	var contact int64
	must(pool.QueryRow(ctx, "SELECT role, contact_id FROM work_portal_accounts WHERE organization_id = $1", orgs["a"]).Scan(&role, &contact))
	if role != "own" || contact == widget.ID {
		t.Errorf("account role = %q, contact = %d (widget %d)", role, contact, widget.ID)
	}
	resend(404, one, c.UUID)
	// The customer signs in with a mailed code.
	login := func() {
		t.Helper()
		send(202, "", "", post, "/v1/work/portal/"+slugs["a"]+"/auth/code", `{"email":"ayse@musteri.test"}`, nil)
		send(200, "", "", post, "/v1/work/portal/"+slugs["a"]+"/auth/verify", `{"email":"ayse@musteri.test","code":"`+box.code()+`"}`, nil)
	}
	login()

	// A second project reuses the account; a closed one is not reopened.
	invite(201, "owner", "a", two, `{"email":"ayse@musteri.test"}`)
	exec("UPDATE work_portal_accounts SET status = 'disabled' WHERE organization_id = $1", orgs["a"])
	if body := accept(409, token(), ""); !strings.Contains(body, "PORTAL_ACCOUNT_CLOSED") {
		t.Error(body)
	}
	if got := list(one); got.Items[0].Status != "disabled" {
		t.Errorf("list = %+v", got)
	}
	exec("UPDATE work_portal_accounts SET status = 'active' WHERE organization_id = $1", orgs["a"])
	accept(200, token(), "")
	if n := count("SELECT count(*) FROM work_portal_accounts WHERE organization_id = $1", orgs["a"]); n != 1 {
		t.Errorf("accounts = %d, want 1", n)
	}

	// Ending one project's access keeps the account and the other project.
	send(403, "member", "a", del, at(one)+"/"+c.UUID.String(), "", nil)
	send(404, "owner", "a", del, at(two)+"/"+c.UUID.String(), "", nil)
	send(200, "owner", "a", del, at(one)+"/"+c.UUID.String(), "", nil)
	if a, b := list(one).Total, list(two).Total; a != 0 || b != 1 {
		t.Errorf("customers = %d and %d, want 0 and 1", a, b)
	}
	login()

	// An existing contact is reused; a blocked one stays out.
	mehmet, err := q.InsertContact(ctx, db.InsertContactParams{OrganizationID: orgs["a"], Name: "Mehmet", Email: pgtype.Text{String: "Mehmet@musteri.test", Valid: true}, Locale: pgtype.Text{String: "en-US", Valid: true}, CustomFields: []byte(`{}`)})
	must(err)
	m := invite(201, "owner", "a", one, `{"email":"mehmet@musteri.test"}`)
	if got := box.sent[len(box.sent)-1].Language; got != "en" {
		t.Errorf("language = %q", got)
	}
	exec("UPDATE contacts SET blocked = TRUE WHERE id = $1", mehmet.ID)
	accept(409, token(), "Mehmet")
	exec("UPDATE contacts SET blocked = FALSE WHERE id = $1", mehmet.ID)
	accept(200, token(), "Başka Ad")
	if got := list(one); got.Items[0].Name != "Mehmet" {
		t.Errorf("list = %+v", got)
	}
	// Deleting the contact ends the account and the access.
	_, err = q.SoftDeleteContact(ctx, db.SoftDeleteContactParams{OrganizationID: orgs["a"], ID: mehmet.ID})
	must(err)
	send(404, "owner", "a", del, at(one)+"/"+m.UUID.String(), "", nil)

	// Withdrawn links and links of an archived project are not found.
	v := invite(201, "owner", "a", one, `{"email":"vazgec@musteri.test"}`)
	send(200, "owner", "a", del, at(one)+"/"+v.UUID.String(), "", nil)
	accept(404, token(), "Vazgeç")
	invite(201, "owner", "a", one, `{"email":"arsiv@musteri.test"}`)
	exec("UPDATE work_projects SET archived_at = NOW() WHERE id = $1", one.ID)
	preview(404, token())
	accept(404, token(), "Arşiv")
	invite(409, "owner", "a", one, `{"email":"yeni@musteri.test"}`)

	// Every change is an event and an audit record; a customer's own has no user.
	if n := count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.project.updated' AND payload::text LIKE '%customers%'", orgs["a"]); n != 12 {
		t.Errorf("project events = %d, want 12", n)
	}
	if n := count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name IN ('work.portal_account.created', 'contact.created') AND payload->>'actor_user_id' IS NULL", orgs["a"]); n != 3 {
		t.Errorf("account and contact events = %d, want 3", n)
	}
	for action, want := range map[string]int{"customer_invited": 7, "customer_joined": 2, "customer_removed": 2} {
		if n := count("SELECT count(*) FROM activity_events WHERE organization_id = $1 AND action = $2", orgs["a"], "work.projects."+action); n != want {
			t.Errorf("audit %s = %d, want %d", action, n, want)
		}
	}
	if n := count("SELECT count(*) FROM work_project_customers WHERE organization_id = $1", orgs["b"]); n != 0 {
		t.Errorf("the other organization has %d customers", n)
	}
}
