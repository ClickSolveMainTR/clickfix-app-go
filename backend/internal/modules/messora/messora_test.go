package messora_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	channelsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/channels/usecase"
	compliancerepo "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/compliance/repository"
	complianceuc "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/compliance/usecase"
	convrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/messora"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	mc "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/messora"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/messora/messoratest"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/crypto"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type loader map[uuid.UUID]int64

func (l loader) LoadPrincipal(_ *http.Request, c jwt.Claims) (authctx.Principal, error) {
	id, _ := uuid.Parse(c.Subject)
	return authctx.Principal{UserID: id, UserInternal: l[id]}, nil
}

// env is a ClickFix API with the Messora module wired to a fake Messora.
type env struct {
	t      *testing.T
	ctx    context.Context
	pool   *pgxpool.Pool
	q      *db.Queries
	fake   *messoratest.Fake
	svc    *messora.Service
	api    *httptest.Server
	tokens *jwt.Manager
	users  map[string]db.User
	orgs   map[string]orgmodel.Organization
	// MCF-3: the inbox and the adapter wired as in the server.
	convs     *convusecase.Service
	adapter   *mc.Adapter
	events    *messora.Events
	instances *channelsusecase.Service
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)
	e := &env{t: t, ctx: ctx, pool: pool, q: q, users: map[string]db.User{}, orgs: map[string]orgmodel.Organization{}}
	e.fake = messoratest.New()
	t.Cleanup(e.fake.Close)

	suffix := uuid.NewString()[:8]
	ids := loader{}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	for _, name := range []string{"ayse", "mehmet"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "mcf-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		e.users[name], ids[u.Uuid] = u, u.ID
		org, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "MCF " + name + " " + suffix, OwnerUserID: u.ID})
		if err != nil {
			t.Fatal(err)
		}
		e.orgs[name] = org
	}
	t.Cleanup(func() {
		bg := context.Background()
		for _, o := range e.orgs {
			for _, tbl := range []string{"outbox_events", "activity_events", "messages", "conversations", "contact_identities", "contacts", "channel_instances"} {
				_, _ = pool.Exec(bg, "DELETE FROM "+tbl+" WHERE organization_id = $1", o.ID)
			}
			_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = $1", o.ID)
		}
		for _, u := range e.users {
			_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = $1", u.ID)
		}
	})

	box, err := crypto.NewSecretBox("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	vault, err := channels.NewVault(box)
	if err != nil {
		t.Fatal(err)
	}
	client := mc.New(mc.Config{BaseURL: e.fake.URL(), ClientID: e.fake.ClientID, ClientSecret: e.fake.ClientSecret, RedirectURI: "http://localhost:3000/api/v1/channels/messora/oauth/callback"})
	e.fake.RedirectURI = "http://localhost:3000/api/v1/channels/messora/oauth/callback"
	e.adapter = mc.NewAdapter(client)
	reg := channels.NewRegistry(e.adapter)
	instances := channelsusecase.New(q, reg, vault)
	e.instances = instances

	e.tokens, err = jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	e.api = httptest.NewServer(mux)
	t.Cleanup(e.api.Close)
	e.svc = messora.New(pool, q, client, vault, instances, messora.Config{PublicAPIURL: e.api.URL, Key: "test-key"}, nil)
	messora.RegisterRoutes(mux, messora.NewHandler(e.svc, nil, nil), e.tokens, ids, orgSvc)
	e.convs = convusecase.New(convrepository.New(pool, q), instances, nil).WithRegistry(reg)
	compliance := &complianceuc.Service{Repo: compliancerepo.New(pool, q)}
	e.events = messora.NewEvents(e.svc, e.convs, compliance)
	e.svc.WithEvents(e.events)
	e.adapter.WithLookup(e.events)
	return e
}

// call sends an authenticated request as a member of their organization.
func (e *env) call(as, method, path string, body any) (int, json.RawMessage) {
	e.t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rdr = bytes.NewReader(raw)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, e.api.URL+path, rdr)
	access, _, _ := e.tokens.IssueAccess(jwt.AccessInput{UserID: e.users[as].Uuid})
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set(orgctx.HeaderName, e.orgs[as].Slug)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&env)
	return resp.StatusCode, env.Data
}

// connect runs the browser flow: start, consent at the fake, callback.
// It returns the callback's redirect query.
func (e *env) connect(as string, ws mc.Workspace, numbers ...mc.Number) url.Values {
	e.t.Helper()
	code, data := e.call(as, http.MethodPost, "/v1/tenant/channels/messora/connect", map[string]any{"accept_terms": true})
	if code != http.StatusOK {
		e.t.Fatalf("connect = %d %s", code, data)
	}
	var start struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(data, &start)
	u, err := url.Parse(start.URL)
	if err != nil || u.Path != "/connect/clickfix" {
		e.t.Fatalf("consent url %q", start.URL)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("organization_id") != e.orgs[as].UUID.String() || q.Get("client_id") != e.fake.ClientID {
		e.t.Fatalf("consent query %v", q)
	}
	grant := messoratest.Grant{Workspace: ws, OrganizationID: e.orgs[as].UUID.String(), Numbers: numbers}
	c := e.fake.Consent(q.Get("code_challenge"), grant)
	return e.callback(as, url.Values{"code": {c}, "state": {q.Get("state")}, "iss": {e.fake.URL()}})
}

func (e *env) callback(as string, v url.Values) url.Values {
	e.t.Helper()
	code, data := e.call(as, http.MethodGet, "/v1/channels/messora/oauth/callback?"+v.Encode(), nil)
	if code != http.StatusOK {
		e.t.Fatalf("callback = %d %s", code, data)
	}
	var out struct {
		RedirectTo string `json:"redirect_to"`
	}
	_ = json.Unmarshal(data, &out)
	path, query, _ := strings.Cut(out.RedirectTo, "?")
	if path != messora.ChannelsPath {
		e.t.Fatalf("redirect %q", out.RedirectTo)
	}
	back, _ := url.ParseQuery(query)
	return back
}

func (e *env) connection(id string) db.MessoraConnection {
	e.t.Helper()
	c, err := e.q.GetMessoraConnectionByUUID(e.ctx, uuid.MustParse(id))
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *env) activeNumbers(id string) []string {
	e.t.Helper()
	rows, err := e.q.ListMessoraNumbers(e.ctx, e.connection(id).ID)
	if err != nil {
		e.t.Fatal(err)
	}
	out := []string{}
	for _, n := range rows {
		if n.Active {
			out = append(out, n.PhoneNumberID.String())
		}
	}
	return out
}

func (e *env) deliver() []int {
	e.t.Helper()
	return e.fake.Deliver(nil)
}

func number(display string) mc.Number {
	return mc.Number{ID: uuid.NewString(), DisplayPhoneNumber: display, VerifiedName: "Test", AIReplies: "messora", Automations: "messora"}
}

func workspace(name string) mc.Workspace { return mc.Workspace{ID: uuid.NewString(), Name: name} }

func TestConnectActivatesAfterSignedTest(t *testing.T) {
	e := newEnv(t)
	n1 := number("+905321111111")
	back := e.connect("ayse", workspace("Ayşe Ltd"), n1)
	if back.Get("messora") != "pending" || back.Get("connection") == "" {
		t.Fatalf("callback = %v", back)
	}
	id := back.Get("connection")
	if c := e.connection(id); c.Status != messora.StatusPending {
		t.Fatalf("status = %s, want pending", c.Status)
	}
	if got := e.activeNumbers(id); len(got) != 0 {
		t.Fatalf("numbers open before activation: %v", got)
	}
	if e.fake.Count("POST /api/v1/workspace/connection/activate") != 0 {
		t.Fatal("activated before the signed test event")
	}
	if codes := e.deliver(); len(codes) != 1 || codes[0] != http.StatusOK {
		t.Fatalf("webhook.test delivery = %v", codes)
	}
	c := e.connection(id)
	if c.Status != messora.StatusActive || e.fake.Count("POST /api/v1/workspace/connection/activate") != 1 {
		t.Fatalf("status = %s, activate calls = %d", c.Status, e.fake.Count("POST /api/v1/workspace/connection/activate"))
	}
	if got := e.activeNumbers(id); len(got) != 1 || got[0] != n1.ID {
		t.Fatalf("active numbers = %v", got)
	}
	// The key and secret are sealed, never in the settings or the list.
	code, data := e.call("ayse", http.MethodGet, "/v1/tenant/channels/messora/connections", nil)
	if code != http.StatusOK || strings.Contains(string(data), "msk_") || strings.Contains(string(data), "whsec_") {
		t.Fatalf("list = %d %s", code, data)
	}
	var list struct {
		Enabled     bool           `json:"enabled"`
		Connections []messora.View `json:"connections"`
	}
	_ = json.Unmarshal(data, &list)
	if !list.Enabled || len(list.Connections) != 1 || list.Connections[0].Status != "active" || len(list.Connections[0].Numbers) != 1 {
		t.Fatalf("list = %s", data)
	}
	var enc string
	if err := e.pool.QueryRow(e.ctx, "SELECT credentials_enc FROM channel_instances WHERE uuid = $1", uuid.MustParse(id)).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, "msk_") || strings.Contains(enc, "whsec_") {
		t.Fatal("credentials stored in clear")
	}
	// The other organization sees nothing of it.
	if code, data := e.call("mehmet", http.MethodGet, "/v1/tenant/channels/messora/connections/"+id, nil); code != http.StatusNotFound {
		t.Fatalf("other org get = %d %s", code, data)
	}
}

func TestCallbackRejectsBadState(t *testing.T) {
	e := newEnv(t)
	if code, _ := e.call("ayse", http.MethodPost, "/v1/tenant/channels/messora/connect", map[string]any{"accept_terms": false}); code != http.StatusUnprocessableEntity && code != http.StatusBadRequest {
		t.Fatalf("connect without terms = %d", code)
	}
	if back := e.callback("ayse", url.Values{"code": {"x"}, "state": {"forged"}}); back.Get("messora_error") != "state" {
		t.Fatalf("forged state = %v", back)
	}
	// A state belongs to the member who started it and is single use.
	_, data := e.call("ayse", http.MethodPost, "/v1/tenant/channels/messora/connect", map[string]any{"accept_terms": true})
	var start struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(data, &start)
	u, _ := url.Parse(start.URL)
	state := u.Query().Get("state")
	if back := e.callback("mehmet", url.Values{"code": {"x"}, "state": {state}}); back.Get("messora_error") != "state" {
		t.Fatalf("someone else's state = %v", back)
	}
	if back := e.callback("ayse", url.Values{"code": {"x"}, "state": {state}}); back.Get("messora_error") != "state" {
		t.Fatalf("reused state = %v", back)
	}
	// Refusal on the consent page.
	_, data = e.call("ayse", http.MethodPost, "/v1/tenant/channels/messora/connect", map[string]any{"accept_terms": true})
	_ = json.Unmarshal(data, &start)
	u, _ = url.Parse(start.URL)
	if back := e.callback("ayse", url.Values{"error": {"access_denied"}, "state": {u.Query().Get("state")}}); back.Get("messora_error") != "access_denied" {
		t.Fatalf("access_denied = %v", back)
	}
	// A wrong issuer (mix-up) is refused.
	_, data = e.call("ayse", http.MethodPost, "/v1/tenant/channels/messora/connect", map[string]any{"accept_terms": true})
	_ = json.Unmarshal(data, &start)
	u, _ = url.Parse(start.URL)
	c := e.fake.Consent(u.Query().Get("code_challenge"), messoratest.Grant{Workspace: workspace("W"), OrganizationID: e.orgs["ayse"].UUID.String()})
	if back := e.callback("ayse", url.Values{"code": {c}, "state": {u.Query().Get("state")}, "iss": {"https://evil.example"}}); back.Get("messora_error") != "invalid_grant" {
		t.Fatalf("wrong iss = %v", back)
	}
}

func TestWebhookSignatureAndDedupe(t *testing.T) {
	e := newEnv(t)
	n1, n2 := number("+905321111111"), number("+905322222222")
	id := e.connect("ayse", workspace("Ayşe Ltd"), n1).Get("connection")
	e.deliver()
	conn := e.connection(id)
	hook := e.api.URL + "/v1/webhooks/channels/messora/" + id
	body := []byte(`{"id":"` + uuid.Must(uuid.NewV7()).String() + `","type":"connection.updated","version":1,"created_at":"2026-12-31T10:00:00Z","data":{}}`)
	if got := messoratest.PostSigned(hook, "whsec_wrong", body, time.Now()); got != http.StatusUnauthorized {
		t.Fatalf("wrong secret = %d", got)
	}
	secret := e.fake.Conn(conn.ConnectionID.String()).Endpoints
	var s string
	for _, ep := range secret {
		s = ep.Secret
	}
	if got := messoratest.PostSigned(hook, s, body, time.Now().Add(-6*time.Minute)); got != http.StatusUnauthorized {
		t.Fatalf("old timestamp = %d", got)
	}
	// Two v1 values (rotation overlap): one valid is enough.
	req, _ := http.NewRequest(http.MethodPost, hook, bytes.NewReader(body))
	ts := time.Now().Unix()
	req.Header.Set(mc.SignatureHeader, "t="+strconv.FormatInt(ts, 10)+",v1=00ff,v1="+mc.Sign(s, ts, body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("rotation overlap = %v %v", resp, err)
	}
	_ = resp.Body.Close()

	// connection.updated: newer applied once; a duplicate and an older one
	// change nothing.
	e.fake.UpdateNumbers(conn.ConnectionID.String(), []mc.Number{n1, n2})
	for _, code := range e.fake.DeliverTwice() {
		if code != http.StatusOK {
			t.Fatalf("duplicate delivery = %d", code)
		}
	}
	if got := e.activeNumbers(id); len(got) != 2 {
		t.Fatalf("after update = %v", got)
	}
	old, _ := json.Marshal(mc.Connection{ConnectionID: conn.ConnectionID.String(), SettingsVersion: 1, Numbers: []mc.Number{}})
	stale := []byte(`{"id":"` + uuid.Must(uuid.NewV7()).String() + `","type":"connection.updated","version":1,"created_at":"2026-12-31T10:00:00Z","data":` + string(old) + `}`)
	if got := messoratest.PostSigned(hook, s, stale, time.Now()); got != http.StatusOK {
		t.Fatalf("stale update = %d", got)
	}
	if got := e.activeNumbers(id); len(got) != 2 {
		t.Fatalf("stale update applied: %v", got)
	}
	// A number closed in Messora disappears here.
	e.fake.UpdateNumbers(conn.ConnectionID.String(), []mc.Number{n2})
	e.deliver()
	if got := e.activeNumbers(id); len(got) != 1 || got[0] != n2.ID {
		t.Fatalf("after closing n1 = %v", got)
	}
}

func TestNumberOpenToOneOrganization(t *testing.T) {
	e := newEnv(t)
	shared := number("+905329999999")
	a := e.connect("ayse", workspace("Ortak"), shared).Get("connection")
	e.deliver()
	// Messora refuses the second organization (number_in_use, no org named).
	back := e.connect("mehmet", workspace("Ortak 2"), shared)
	if back.Get("messora_error") != mc.CodeNumberInUse {
		t.Fatalf("second org = %v", back)
	}
	// ClickFix keeps its own guard too, also when two activations race.
	e.fake.AllowSharedNumbers = true
	ids := []string{}
	for i := 0; i < 2; i++ {
		ids = append(ids, e.connect("mehmet", workspace("Yarış "+strconv.Itoa(i)), shared).Get("connection"))
	}
	if e.fake.Pending() != 2 {
		t.Fatalf("queued tests = %d", e.fake.Pending())
	}
	e.fake.DeliverParallel()
	e.deliver() // Messora's retry of an activation that lost the race
	active := 0
	for _, id := range append(ids, a) {
		active += len(e.activeNumbers(id))
	}
	if active != 1 || len(e.activeNumbers(a)) != 1 {
		t.Fatalf("shared number open %d times (first org %v)", active, e.activeNumbers(a))
	}
}

func TestReconnectReplacesOld(t *testing.T) {
	e := newEnv(t)
	ws := workspace("Ayşe Ltd")
	n1 := number("+905321111111")
	first := e.connect("ayse", ws, n1).Get("connection")
	e.deliver()
	second := e.connect("ayse", ws, n1).Get("connection")
	if e.connection(first).Status != messora.StatusActive {
		t.Fatal("old connection dropped before the new one activated")
	}
	e.deliver() // webhook.test of the new one → activate → revoked(replaced) for the old
	e.deliver()
	if c := e.connection(first); c.Status != messora.StatusDisconnected || c.DisconnectReason != messora.ReasonReplaced {
		t.Fatalf("old = %s/%s", c.Status, c.DisconnectReason)
	}
	if e.connection(second).Status != messora.StatusActive || len(e.activeNumbers(second)) != 1 {
		t.Fatalf("new = %s %v", e.connection(second).Status, e.activeNumbers(second))
	}
	// Two workspaces at once: events reach the right connection.
	other := e.connect("ayse", workspace("İkinci"), number("+905323333333")).Get("connection")
	e.deliver()
	if e.connection(other).Status != messora.StatusActive || e.connection(second).Status != messora.StatusActive {
		t.Fatal("second workspace replaced the first")
	}
	e.fake.UpdateNumbers(e.connection(other).ConnectionID.String(), []mc.Number{})
	e.deliver()
	if len(e.activeNumbers(other)) != 0 || len(e.activeNumbers(second)) != 1 {
		t.Fatalf("update reached the wrong connection: other %v second %v", e.activeNumbers(other), e.activeNumbers(second))
	}
}

func TestRevokedAndUnauthorized(t *testing.T) {
	e := newEnv(t)
	id := e.connect("ayse", workspace("Ayşe Ltd"), number("+905321111111")).Get("connection")
	e.deliver()
	conn := e.connection(id)
	e.fake.Revoke(conn.ConnectionID.String(), "uninstalled")
	if codes := e.deliver(); len(codes) != 1 || codes[0] != http.StatusOK {
		t.Fatalf("revoked delivery = %v", codes)
	}
	c := e.connection(id)
	if c.Status != messora.StatusDisconnected || c.DisconnectReason != "uninstalled" || len(e.activeNumbers(id)) != 0 {
		t.Fatalf("after revoked: %s/%s %v", c.Status, c.DisconnectReason, e.activeNumbers(id))
	}
	// Later events close the endpoint.
	body := []byte(`{"id":"` + uuid.Must(uuid.NewV7()).String() + `","type":"message.received","version":1,"created_at":"2026-12-31T10:00:00Z","data":{}}`)
	var s string
	for _, ep := range e.fake.Conn(conn.ConnectionID.String()).Endpoints {
		s = ep.Secret
	}
	if got := messoratest.PostSigned(e.api.URL+"/v1/webhooks/channels/messora/"+id, s, body, time.Now()); got != http.StatusGone {
		t.Fatalf("event after revoke = %d", got)
	}

	// 401 on any call: "Bağlantı koptu".
	id2 := e.connect("ayse", workspace("Başka"), number("+905324444444")).Get("connection")
	e.deliver()
	e.fake.FailWith = http.StatusUnauthorized
	if code, _ := e.call("ayse", http.MethodPost, "/v1/tenant/channels/messora/connections/"+id2+"/refresh", nil); code != http.StatusOK {
		t.Fatalf("refresh = %d", code)
	}
	e.fake.FailWith = 0
	c2 := e.connection(id2)
	if c2.Status != messora.StatusDisconnected || c2.DisconnectReason != messora.ReasonUnauthorized {
		t.Fatalf("after 401: %s/%s", c2.Status, c2.DisconnectReason)
	}
	var status, lastErr string
	_ = e.pool.QueryRow(e.ctx, "SELECT status, last_error FROM channel_instances WHERE uuid = $1", c2.Uuid).Scan(&status, &lastErr)
	if status != "disconnected" || lastErr != messora.DisconnectedMessage {
		t.Fatalf("channel = %s %q", status, lastErr)
	}
}

func TestRevokeFromClickFixAndSweep(t *testing.T) {
	e := newEnv(t)
	id := e.connect("ayse", workspace("Ayşe Ltd"), number("+905321111111")).Get("connection")
	e.deliver()
	if code, data := e.call("ayse", http.MethodDelete, "/v1/tenant/channels/messora/connections/"+id, nil); code != http.StatusOK {
		t.Fatalf("revoke = %d %s", code, data)
	}
	if e.fake.Count("POST /api/v1/connect/revoke") != 1 || e.connection(id).DisconnectReason != messora.ReasonRevoked {
		t.Fatalf("revoke calls = %d", e.fake.Count("POST /api/v1/connect/revoke"))
	}
	// A pending connection older than 30 minutes is dropped by the sweep.
	pending := e.connect("ayse", workspace("Yarım"), number("+905325555555")).Get("connection")
	if _, err := e.pool.Exec(e.ctx, "UPDATE messora_connections SET created_at = NOW() - INTERVAL '31 minutes' WHERE uuid = $1", uuid.MustParse(pending)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Sweep(e.ctx); err != nil {
		t.Fatal(err)
	}
	if c := e.connection(pending); c.Status != messora.StatusDisconnected || c.DisconnectReason != messora.ReasonExpired {
		t.Fatalf("pending after sweep = %s/%s", c.Status, c.DisconnectReason)
	}
	// Its late test event closes the endpoint.
	if codes := e.deliver(); len(codes) != 1 || codes[0] != http.StatusGone {
		t.Fatalf("late test = %v", codes)
	}
	// Organization deletion revokes what is left.
	live := e.connect("ayse", workspace("Son"), number("+905326666666")).Get("connection")
	e.deliver()
	if err := e.svc.OrganizationDeleted(e.ctx, e.orgs["ayse"].ID); err != nil {
		t.Fatal(err)
	}
	if e.connection(live).Status != messora.StatusDisconnected {
		t.Fatal("organization deletion did not revoke")
	}
}
