package work_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	attachmentsrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/repository"
	attachmentsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/usecase"
	convrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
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
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// requestResolver gives each user their own permissions.
type requestResolver struct {
	orgs  map[string]int64
	perms map[int64][]string
}

func (s requestResolver) Resolve(_ context.Context, ref string, userID int64) (orgctx.Scope, error) {
	id, ok := s.orgs[ref]
	if !ok {
		return orgctx.Scope{}, orgctx.ErrNotMember
	}
	return orgctx.Scope{ID: id, UUID: uuid.New(), Slug: ref, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember, Permissions: s.perms[userID]}, nil
}

// refuseResolve is a guard that lets nothing be resolved while it is on.
type refuseResolve struct{ on bool }

func (g *refuseResolve) CheckResolve(context.Context, db.Conversation) error {
	if g.on {
		return errors.New("fill in the form")
	}
	return nil
}

type requestFixture struct {
	t       *testing.T
	ctx     context.Context
	pool    *pgxpool.Pool
	q       *db.Queries
	access  *authz.Service
	mux     *http.ServeMux
	tokens  *jwt.Manager
	users   map[string]db.User
	orgs    map[string]int64
	slugs   map[string]string
	inboxes map[string]uuid.UUID
	inbox   *convusecase.Service
	guard   *refuseResolve
	mail    *portalMail
	files   *attachmentsusecase.Service
	scanner *wordScanner
}

// newRequestFixture has the organizations a and b, both with an inbox, and
// owner (sees every conversation), ali and veli (see their own and the
// unassigned ones), disi (sees every conversation) and izinsiz (has no inbox).
func newRequestFixture(t *testing.T) *requestFixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	f := &requestFixture{
		t: t, ctx: context.Background(), mux: http.NewServeMux(), users: map[string]db.User{}, orgs: map[string]int64{}, slugs: map[string]string{},
		inboxes: map[string]uuid.UUID{}, guard: &refuseResolve{}, mail: &portalMail{},
	}
	pool, err := pgxpool.New(f.ctx, dsn)
	f.must(err)
	t.Cleanup(pool.Close)
	f.pool, f.q = pool, db.New(pool)
	suffix := uuid.NewString()[:8]
	read, manage, all := rbac.PermTenantConversationsRead, rbac.PermTenantConversationsManage, rbac.PermTenantConversationsReadAll
	ids, userIDs, perms := userLoader{}, []int64{}, map[int64][]string{}
	for name, more := range map[string][]string{"owner": {read, manage, all}, "ali": {read, manage}, "veli": {read, manage}, "disi": {read, manage, all}, "izinsiz": {}} {
		u, err := f.q.CreateUser(f.ctx, db.CreateUserParams{Email: "req-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: "Selin", Surname: name, Status: "active"})
		f.must(err)
		f.users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
		perms[u.ID] = append([]string{rbac.PermTenantWorkAccess}, more...)
	}
	orgSvc, orgIDs := orgusecase.New(orgrepository.NewPostgres(pool, f.q), nil), []int64{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(f.ctx, orgmodel.CreateOrganizationInput{Name: "Req " + name + suffix, OwnerUserID: f.users["owner"].ID})
		f.must(err)
		for _, m := range []string{"ali", "veli", "disi", "izinsiz"} {
			_, err := orgSvc.AddMember(f.ctx, o.UUID, f.users[m].Uuid, "agent")
			f.must(err)
		}
		f.orgs[name], f.slugs[name], orgIDs = o.ID, o.Slug, append(orgIDs, o.ID)
		var inbox uuid.UUID
		f.must(pool.QueryRow(f.ctx, "INSERT INTO channel_instances (organization_id, channel_type, name, external_id) VALUES ($1, 'test', 'Test', $2) RETURNING uuid", o.ID, uuid.NewString()).Scan(&inbox))
		f.inboxes[name] = inbox
	}
	t.Cleanup(func() {
		for _, stmt := range []string{"DELETE FROM outbox_events WHERE organization_id = ANY($1)", "DELETE FROM activity_events WHERE organization_id = ANY($1)", "DELETE FROM organizations WHERE id = ANY($1)"} {
			if _, err := pool.Exec(context.Background(), stmt, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(context.Background(), "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	f.tokens, err = jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	f.must(err)
	f.access, err = authz.New(pool, f.q, nil, "test")
	f.must(err)
	f.inbox = convusecase.New(convrepository.New(pool, f.q), nil, nil).WithResolveGuard(f.guard)
	f.scanner = &wordScanner{}
	f.files = attachmentsusecase.New(attachmentsrepository.NewPostgres(pool, f.q), storage.NewMemory(), "work-test-secret", config.AttachmentConfig{MaxFileBytes: 1 << 10}, nil).WithScanner(f.scanner)

	// The portal reads the organization by its slug.
	resolver := requestResolver{orgs: map[string]int64{"a": f.orgs["a"], "b": f.orgs["b"], f.slugs["a"]: f.orgs["a"], f.slugs["b"]: f.orgs["b"]}, perms: perms}
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.orgs["a"]: true, f.orgs["b"]: true}})
	rec, projects := activity.NewRecorder(f.q, nil), usecase.NewProjects(pool, f.q, f.access, f.access)
	portal := handler.NewPortal(usecase.NewPortal(pool, f.q, f.mail, nil), rec, ratelimit.New(nil, "test"))
	work.RegisterProjectRoutes(f.mux, svc, handler.NewProjects(projects, rec), f.tokens, ids, resolver)
	work.RegisterConfigRoutes(f.mux, svc, handler.NewConfig(usecase.NewConfig(projects), rec), f.tokens, ids, resolver)
	work.RegisterPortalRoutes(f.mux, svc, portal, f.tokens, ids, resolver)
	work.RegisterRequestRoutes(f.mux, svc, handler.NewRequests(usecase.NewRequests(projects, f.inbox), usecase.NewPortalRequests(f.q).WithInbox(f.inbox, f.files), rec), portal, f.tokens, ids, resolver)
	return f
}

func (f *requestFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *requestFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.pool.Exec(f.ctx, sql, args...)
	f.must(err)
}

func (f *requestFixture) count(sql string, args ...any) (n int) {
	f.t.Helper()
	f.must(f.pool.QueryRow(f.ctx, sql, args...).Scan(&n))
	return n
}

// project is a private one: only the people named here see it.
func (f *requestFixture) project(org, key string, roles map[string]string) db.WorkProject {
	f.t.Helper()
	d, err := f.q.CreateDepartment(f.ctx, db.CreateDepartmentParams{OrganizationID: f.orgs[org], Name: "Dep " + key, AiEnabled: true})
	f.must(err)
	p, err := f.q.CreateWorkProject(f.ctx, db.CreateWorkProjectParams{OrganizationID: f.orgs[org], OwnerDepartmentID: d.ID, Key: key, Name: "Proje " + key, Privacy: "private"})
	f.must(err)
	for user, role := range roles {
		f.must(f.access.Write(f.ctx, f.q, f.orgs[org], []authz.Tuple{{Object: authz.Object{Type: authz.TypeProject, ID: p.ID}, Relation: role, Subject: authz.User(f.users[user].ID)}}, nil))
	}
	return p
}

func (f *requestFixture) contact(org, name string, company int64) db.Contact {
	f.t.Helper()
	c, err := f.q.InsertContact(f.ctx, db.InsertContactParams{
		OrganizationID: f.orgs[org], Name: name, CompanyID: pgtype.Int8{Int64: company, Valid: company != 0}, CustomFields: []byte(`{}`),
	})
	f.must(err)
	return c
}

// conversation is unassigned unless assignee is given.
func (f *requestFixture) conversation(org string, c db.Contact, subject, assignee string) db.Conversation {
	f.t.Helper()
	conv, err := f.inbox.Create(f.ctx, f.orgs[org], convusecase.Actor{ID: f.users["owner"].ID}, convusecase.CreateInput{Contact: c.Uuid, Inbox: f.inboxes[org], Subject: subject})
	f.must(err)
	to := pgtype.Int8{}
	if assignee != "" {
		to = pgtype.Int8{Int64: f.users[assignee].ID, Valid: true}
	}
	f.exec("UPDATE conversations SET assignee_user_id = $2 WHERE id = $1", conv.ID, to)
	return conv
}

// send is a request with the given Authorization; the body is the answer.
func (f *requestFixture) send(want int, auth, org, method, path string, in, out any) string {
	f.t.Helper()
	raw := []byte{}
	if in != nil {
		raw, _ = json.Marshal(in)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	req.Header.Set("Authorization", auth)
	req.Header.Set(orgctx.HeaderName, org)
	rr := httptest.NewRecorder()
	f.mux.ServeHTTP(rr, req)
	if rr.Code != want {
		f.t.Fatalf("%s %s = %d, want %d: %s", method, path, rr.Code, want, rr.Body)
	}
	if out != nil {
		f.must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{out}))
	}
	return rr.Body.String()
}

func (f *requestFixture) user(name string) string {
	f.t.Helper()
	token, _, err := f.tokens.IssueAccess(jwt.AccessInput{UserID: f.users[name].Uuid})
	f.must(err)
	return "Bearer " + token
}

// TestRequests covers TMS-46 in the panel over HTTP: linking, who sees what,
// moving, the status and the state of the conversation, isolation, events and
// audit.
func TestRequests(t *testing.T) {
	f := newRequestFixture(t)
	checkAudit(t, f.orgs["a"])
	const get, post, put, patch, del = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete
	type obj = map[string]any
	call := func(want int, as, org, method, path string, in any) (out model.RequestLink) {
		t.Helper()
		f.send(want, f.user(as), org, method, "/v1/work/"+path, in, &out)
		return out
	}
	code := func(want int, code, as, method, path string, in any) {
		t.Helper()
		if body := f.send(want, f.user(as), "a", method, "/v1/work/"+path, in, nil); !strings.Contains(body, code) {
			t.Errorf("%s %s = %s, want %s", method, path, body, code)
		}
	}
	one := f.project("a", "ONE", map[string]string{"owner": authz.Manager, "ali": authz.Editor, "veli": authz.Viewer})
	two := f.project("a", "TWO", map[string]string{"owner": authz.Manager, "disi": authz.Editor})
	foreign := f.project("b", "FOR", map[string]string{"owner": authz.Manager, "ali": authz.Editor})
	list := func(as, query string) []string {
		t.Helper()
		var page struct {
			Items []model.Request
			Total int
		}
		f.send(200, f.user(as), "a", get, "/v1/work/projects/"+one.Uuid.String()+"/requests"+query, nil, &page)
		out := []string{}
		for _, it := range page.Items {
			out = append(out, it.Subject)
		}
		if page.Total != len(out) {
			t.Errorf("total = %d, items = %v", page.Total, out)
		}
		slices.Sort(out)
		return out
	}
	expect := func(got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("requests = %v, want %v", got, want)
		}
	}
	at := func(c db.Conversation) string { return "requests/" + c.Uuid.String() }
	to := func(p db.WorkProject) obj { return obj{"project_uuid": p.Uuid} }

	var config model.Config
	f.send(200, f.user("owner"), "a", get, "/v1/work/projects/"+one.Uuid.String()+"/config", nil, &config)
	if len(config.RequestStatuses.Items) != 4 || len(config.RequestCategories.Items) != 3 {
		t.Fatalf("config = %+v", config)
	}
	status := func(name string) uuid.UUID {
		t.Helper()
		i := slices.IndexFunc(config.RequestStatuses.Items, func(it model.ConfigItem) bool { return it.Name == name })
		if i < 0 {
			t.Fatalf("no status %s", name)
		}
		return config.RequestStatuses.Items[i].UUID
	}
	bug := config.RequestCategories.Items[1]

	ayse := f.contact("a", "Ayşe", 0)
	open := f.conversation("a", ayse, "Giriş yapamıyorum", "")
	owners := f.conversation("a", ayse, "Fatura", "owner")
	other := f.conversation("b", f.contact("b", "Yabancı", 0), "Başka işletme", "")

	// A conversation is linked by whoever edits the project and sees it.
	if got := call(200, "ali", "a", get, at(open), nil); got.Project != nil || got.Hidden || got.CanEdit {
		t.Errorf("link = %+v", got)
	}
	call(403, "izinsiz", "a", put, at(open), to(one))
	call(403, "veli", "a", put, at(open), to(one))
	call(404, "disi", "a", put, at(open), to(one))
	call(404, "ali", "a", put, at(owners), to(one)) // somebody else's conversation
	call(404, "ali", "a", put, at(other), to(one))
	call(404, "ali", "a", put, at(open), to(foreign))
	code(400, "category_uuid", "ali", put, at(open), obj{"project_uuid": one.Uuid, "category_uuid": uuid.New()})
	got := call(200, "ali", "a", put, at(open), obj{"project_uuid": one.Uuid, "category_uuid": bug.UUID})
	if got.Project == nil || got.Project.UUID != one.Uuid || !got.CanEdit || got.Request.Status.Name != "Yeni" || got.Request.Category.UUID != bug.UUID || got.Request.Contact.Name != "Ayşe" {
		t.Errorf("link = %+v %+v", got, got.Request)
	}
	call(200, "ali", "a", put, at(open), to(one)) // already there
	call(200, "owner", "a", put, at(owners), to(one))

	// The list needs the project and the inbox: neither opens the other.
	expect(list("owner", ""), "Fatura", "Giriş yapamıyorum")
	expect(list("ali", ""), "Giriş yapamıyorum")
	expect(list("veli", ""), "Giriş yapamıyorum")
	expect(list("owner", "?q=ayşe&category="+bug.UUID.String()), "Giriş yapamıyorum")
	expect(list("owner", "?q=fatura&status="+status("Yeni").String()), "Fatura")
	expect(list("owner", "?status="+status("Çözüldü").String()))
	path := "projects/" + one.Uuid.String() + "/requests"
	code(400, "status", "owner", get, path+"?status=x", nil)
	call(404, "disi", "a", get, path, nil)
	call(403, "izinsiz", "a", get, path, nil)
	call(404, "ali", "b", get, path, nil)
	call(404, "ali", "a", get, at(owners), nil)

	// Who does not see the project learns that there is one, not which.
	body := f.send(200, f.user("disi"), "a", get, "/v1/work/"+at(open), nil, nil)
	if !strings.Contains(body, `"hidden":true`) || strings.Contains(body, "ONE") || strings.Contains(body, one.Uuid.String()) {
		t.Errorf("hidden link = %s", body)
	}
	code(409, "WORK_REQUEST_LINKED", "disi", put, at(open), to(two))
	call(404, "disi", "a", patch, at(open), obj{"category_uuid": nil})
	call(404, "disi", "a", del, at(open), nil)
	if got := call(200, "veli", "a", get, at(open), nil); got.Project == nil || got.CanEdit {
		t.Errorf("viewer = %+v", got)
	}
	call(403, "veli", "a", patch, at(open), obj{"category_uuid": nil})
	call(403, "veli", "a", del, at(open), nil)

	// The status moves the conversation, and the conversation the status.
	state := func(c db.Conversation) (s string) {
		t.Helper()
		f.must(f.pool.QueryRow(f.ctx, "SELECT status FROM conversations WHERE id = $1", c.ID).Scan(&s))
		return s
	}
	set := func(name string) string {
		t.Helper()
		return call(200, "ali", "a", patch, at(open), obj{"status_uuid": status(name)}).Request.Status.Name
	}
	if got := set("İnceleniyor"); got != "İnceleniyor" || state(open) != "open" {
		t.Errorf("status = %s, conversation %s", got, state(open))
	}
	if got := set("Müşteri bekleniyor"); got != "Müşteri bekleniyor" || state(open) != "pending" {
		t.Errorf("status = %s, conversation %s", got, state(open))
	}
	inbox := func(c db.Conversation, to string) {
		t.Helper()
		_, err := f.inbox.Update(f.ctx, convusecase.UpdateInput{OrganizationID: f.orgs["a"], ConversationUUID: c.Uuid, Status: &to})
		f.must(err)
	}
	now := func(c db.Conversation) string {
		t.Helper()
		return call(200, "owner", "a", get, at(c), nil).Request.Status.Name
	}
	inbox(open, "closed")
	if got := now(open); got != "Çözüldü" {
		t.Errorf("closed: status = %s", got)
	}
	inbox(open, "open")
	if got := now(open); got != "Yeni" {
		t.Errorf("reopened: status = %s", got)
	}
	f.guard.on = true
	code(400, "status_uuid", "ali", patch, at(open), obj{"status_uuid": status("Çözüldü"), "category_uuid": nil})
	f.guard.on = false
	if got := call(200, "ali", "a", get, at(open), nil).Request; got.Status.Name != "Yeni" || got.Category == nil {
		t.Errorf("a refused change was saved: %+v", got)
	}
	code(400, "status_uuid", "ali", patch, at(open), obj{"status_uuid": bug.UUID})
	if got := call(200, "ali", "a", patch, at(open), obj{"category_uuid": nil}).Request.Category; got != nil {
		t.Errorf("category = %+v", got)
	}
	call(200, "ali", "a", patch, at(open), obj{"category_uuid": nil}) // no change

	// A set of its own: requests keep an item of the same name.
	call(200, "ali", "a", patch, at(open), obj{"category_uuid": bug.UUID, "status_uuid": status("İnceleniyor")})
	kind := "projects/" + one.Uuid.String() + "/config/"
	item := func(name, category string) obj {
		if category == "" {
			return obj{"name": name, "color": "#3b82f6"}
		}
		return obj{"name": name, "color": "#3b82f6", "category": category}
	}
	code(400, "category_required", "owner", put, kind+"request_status", obj{"items": []obj{item("Açık", "open"), item("Bitti", "resolved")}})
	code(400, "category", "owner", put, kind+"request_status", obj{"items": []obj{item("Açık", "todo")}})
	f.send(200, f.user("owner"), "a", put, "/v1/work/"+kind+"request_status", obj{"items": []obj{
		item("Sırada", "open"), item("inceleniyor", "open"), item("Bekliyor", "pending"), item("Bitti", "resolved")}}, &config)
	f.send(200, f.user("owner"), "a", put, "/v1/work/"+kind+"request_category", obj{"items": []obj{item("Öneri", "")}}, &config)
	if got := call(200, "ali", "a", get, at(open), nil).Request; got.Status.Name != "inceleniyor" || got.Category != nil {
		t.Errorf("own sets: %+v", got)
	}
	if got := now(owners); got != "Sırada" {
		t.Errorf("own sets: status = %s", got)
	}

	// Moving takes the right to edit both projects; the status starts over.
	call(404, "ali", "a", put, at(open), to(two))
	if got := call(200, "owner", "a", put, at(open), to(two)); got.Project.UUID != two.Uuid || got.Request.Status.Name != "Yeni" {
		t.Errorf("moved = %+v %+v", got.Project, got.Request)
	}
	code(409, "WORK_REQUEST_LINKED", "ali", put, at(open), to(one))
	expect(list("owner", ""), "Fatura")

	// A new request is a conversation of the caller's.
	in := func(change obj) obj {
		out := obj{"contact_uuid": ayse.Uuid, "inbox_uuid": f.inboxes["a"], "subject": " Telefonla aradı "}
		for k, v := range change {
			out[k] = v
		}
		return out
	}
	call(403, "veli", "a", post, path, in(nil))
	call(404, "disi", "a", post, path, in(nil))
	before := f.count("SELECT count(*) FROM conversations WHERE organization_id = $1", f.orgs["a"])
	for field, value := range map[string]any{"subject": " ", "contact_uuid": uuid.New(), "inbox_uuid": f.inboxes["b"], "category_uuid": uuid.New()} {
		code(400, field, "ali", post, path, in(obj{field: value}))
	}
	if n := f.count("SELECT count(*) FROM conversations WHERE organization_id = $1", f.orgs["a"]); n != before {
		t.Errorf("a refused request left %d conversations", n-before)
	}
	made := call(201, "ali", "a", post, path, in(nil))
	if made.Project.UUID != one.Uuid || made.Request.Subject != "Telefonla aradı" || made.Request.Assignee == nil || made.Request.Assignee.UUID != f.users["ali"].Uuid {
		t.Errorf("created = %+v", made.Request)
	}
	expect(list("ali", ""), "Telefonla aradı")

	// A merge takes the project along; one that is a request already stays it.
	actor := convusecase.Actor{ID: f.users["owner"].ID}
	plain := f.conversation("a", ayse, "Aynı konu", "")
	_, err := f.inbox.Merge(f.ctx, f.orgs["a"], actor, plain.Uuid, owners.Uuid)
	f.must(err)
	expect(list("owner", ""), "Aynı konu", "Telefonla aradı")
	code(409, "WORK_REQUEST_MERGED", "owner", put, at(owners), to(one))
	_, err = f.inbox.Merge(f.ctx, f.orgs["a"], actor, plain.Uuid, open.Uuid)
	f.must(err)
	if got := call(200, "owner", "a", get, at(plain), nil).Project; got.UUID != one.Uuid {
		t.Errorf("after the merge = %+v", got)
	}
	// So does a split.
	var message uuid.UUID
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO messages (organization_id, conversation_id, direction, sender_type, sender_contact_id, content, status)
		VALUES ($1, $2, 'in', 'contact', $3, 'Bir de şu var', 'received') RETURNING uuid`, f.orgs["a"], plain.ID, ayse.ID).Scan(&message))
	_, err = f.inbox.Split(f.ctx, convusecase.SplitInput{OrganizationID: f.orgs["a"], Actor: actor, ConversationUUID: plain.Uuid, MessageUUID: message, Subject: "İkinci konu"})
	f.must(err)
	expect(list("owner", ""), "Aynı konu", "Telefonla aradı", "İkinci konu")

	// Unlinking keeps the conversation. An archived project is read-only.
	call(200, "owner", "a", del, at(plain), nil)
	call(404, "owner", "a", del, at(plain), nil)
	if state(plain) != "open" {
		t.Error("the conversation went with the link")
	}
	f.exec("UPDATE work_projects SET archived_at = now() WHERE id = $1", one.ID)
	code(409, "PROJECT_ARCHIVED", "owner", put, at(plain), to(one))
	id := "requests/" + made.Request.UUID.String()
	code(409, "PROJECT_ARCHIVED", "ali", patch, id, obj{"status_uuid": config.RequestStatuses.Items[3].UUID})
	if got := call(200, "ali", "a", get, id, nil); got.CanEdit || got.Request.ConversationStatus != "open" {
		t.Errorf("archived = %+v", got)
	}

	for event, want := range map[string]int{"created": 3, "updated": 5, "removed": 1} {
		if n := f.count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = $2", f.orgs["a"], "work.request."+event); n != want {
			t.Errorf("events %s = %d, want %d", event, n, want)
		}
	}
	if n := f.count("SELECT count(*) FROM work_requests WHERE organization_id = $1", f.orgs["b"]); n != 0 {
		t.Errorf("the other organization has %d requests", n)
	}
}
