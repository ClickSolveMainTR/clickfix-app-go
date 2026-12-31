// Package messoratest is a fake Messora for tests (contract v1 draft 2): the
// OAuth token and revoke endpoints, the connection API and signed webhook
// deliveries. Nothing here talks to the real Messora.
package messoratest

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/messora"
	"github.com/google/uuid"
)

// Fake is a running fake Messora.
type Fake struct {
	Server       *httptest.Server
	ClientID     string
	ClientSecret string
	RedirectURI  string

	mu          sync.Mutex
	codes       map[string]*pendingCode
	conns       map[string]*Conn  // by api key
	numberOwner map[string]string // number id → organization id (active binding)
	queue       []delivery
	// Requests counts calls by "METHOD path".
	Requests map[string]int
	// FailWith answers every connection API call with this status (e.g. 401).
	FailWith int
	// AllowSharedNumbers turns off Messora's own number_in_use check, so
	// tests reach ClickFix's guard.
	AllowSharedNumbers bool
	now                func() time.Time
	cs                 *convState
}

// Conn is one connection as Messora keeps it.
type Conn struct {
	ID              string
	Key             string
	Workspace       messora.Workspace
	OrganizationID  string
	Numbers         []messora.Number
	Status          string // pending, active, revoked
	SettingsVersion int64
	Endpoints       map[string]Endpoint
}

// Endpoint is a registered webhook endpoint.
type Endpoint struct {
	ID     string
	URL    string
	Secret string
}

type pendingCode struct {
	challenge string
	grant     Grant
	used      bool
}

// Grant is what a consent produces.
type Grant struct {
	Workspace      messora.Workspace
	OrganizationID string
	Numbers        []messora.Number
}

type delivery struct {
	url, secret string
	body        []byte
}

// New starts a fake. Close it with t.Cleanup(f.Close).
func New() *Fake {
	f := &Fake{
		ClientID: "clickfix-test", ClientSecret: "test-client-secret",
		codes: map[string]*pendingCode{}, conns: map[string]*Conn{}, numberOwner: map[string]string{},
		Requests: map[string]int{}, now: time.Now,
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// Close stops the server.
func (f *Fake) Close() { f.Server.Close() }

// URL is the base URL (the Messora app origin).
func (f *Fake) URL() string { return f.Server.URL }

// Consent simulates the member approving the consent page: it returns the
// code the callback would carry for that PKCE challenge.
func (f *Fake) Consent(codeChallenge string, g Grant) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	code := "code_" + randHex(8)
	f.codes[code] = &pendingCode{challenge: codeChallenge, grant: g}
	return code
}

// Conn returns a connection by id.
func (f *Fake) Conn(id string) *Conn {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// Count returns how often "METHOD path" was called.
func (f *Fake) Count(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Requests[key]
}

// Event builds a signed event for a connection's endpoints and queues it.
func (f *Fake) Event(connectionID, typ string, data any) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var c *Conn
	for _, x := range f.conns {
		if x.ID == connectionID {
			c = x
		}
	}
	if c == nil {
		return ""
	}
	return f.queueEvent(c, typ, data)
}

func (f *Fake) queueEvent(c *Conn, typ string, data any) string {
	raw, _ := json.Marshal(data)
	id := uuid.Must(uuid.NewV7()).String()
	body, _ := json.Marshal(messora.Envelope{ID: id, Type: typ, Version: 1, CreatedAt: f.now().UTC(), Data: raw})
	for _, ep := range c.Endpoints {
		f.queue = append(f.queue, delivery{url: ep.URL, secret: ep.Secret, body: body})
	}
	return id
}

// Deliver posts every queued event (signed) and returns the status codes.
// to rewrites the registered URL (the test server instead of the public
// API URL); nil keeps it.
func (f *Fake) Deliver(to func(string) string) []int {
	f.mu.Lock()
	q := f.queue
	f.queue = nil
	f.mu.Unlock()
	out := []int{}
	for _, d := range q {
		u := d.url
		if to != nil {
			u = to(u)
		}
		out = append(out, PostSigned(u, d.secret, d.body, f.now()))
	}
	return out
}

// Pending reports how many deliveries are queued.
func (f *Fake) Pending() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.queue)
}

// PostSigned posts a body with a valid Messora-Signature.
func PostSigned(u, secret string, body []byte, at time.Time) int {
	req, _ := http.NewRequest(http.MethodPost, u, bytes.NewReader(body))
	ts := at.Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(messora.SignatureHeader, "t="+strconv.FormatInt(ts, 10)+",v1="+messora.Sign(secret, ts, body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests[r.Method+" "+r.URL.Path]++
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	str := func(k string) string { s, _ := body[k].(string); return s }
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/connect/token":
		f.token(w, str)
		return
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/connect/revoke":
		c := f.auth(w, r)
		if c == nil {
			return
		}
		f.revoke(c)
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"revoked": true}})
		return
	}
	c := f.auth(w, r)
	if c == nil {
		return
	}
	if f.FailWith != 0 {
		writeErr(w, f.FailWith, "FAKE_FAILURE", "fake failure")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/workspace")
	if f.serveConversations(w, r, c, path, raw) {
		return
	}
	switch {
	case r.Method == http.MethodGet && path == "/connection":
		writeJSON(w, http.StatusOK, map[string]any{"data": connectionBody(c)})
	case r.Method == http.MethodPost && path == "/connection/activate":
		f.activate(w, c)
	case r.Method == http.MethodPost && path == "/webhook-endpoints":
		ep := Endpoint{ID: uuid.NewString(), URL: str("url"), Secret: "whsec_" + randHex(16)}
		c.Endpoints[ep.ID] = ep
		writeJSON(w, http.StatusCreated, map[string]any{"data": map[string]any{"endpoint": map[string]any{"id": ep.ID, "url": ep.URL}, "secret": ep.Secret}})
	case r.Method == http.MethodPost && strings.HasPrefix(path, "/webhook-endpoints/") && strings.HasSuffix(path, "/test"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/webhook-endpoints/"), "/test")
		ep, ok := c.Endpoints[id]
		if !ok {
			writeErr(w, http.StatusNotFound, "NOT_FOUND", "endpoint not found")
			return
		}
		raw, _ := json.Marshal(map[string]any{"endpoint_id": ep.ID})
		body, _ := json.Marshal(messora.Envelope{ID: uuid.Must(uuid.NewV7()).String(), Type: "webhook.test", Version: 1, CreatedAt: f.now().UTC(), Data: raw})
		f.queue = append(f.queue, delivery{url: ep.URL, secret: ep.Secret, body: body})
		writeJSON(w, http.StatusCreated, map[string]any{"data": map[string]any{"id": uuid.NewString()}})
	default:
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "unknown fake route "+r.Method+" "+path)
	}
}

func (f *Fake) token(w http.ResponseWriter, str func(string) string) {
	if str("client_id") != f.ClientID || str("client_secret") != f.ClientSecret {
		writeOAuthErr(w, http.StatusUnauthorized, messora.CodeInvalidClient)
		return
	}
	pc, ok := f.codes[str("code")]
	if !ok || pc.used || str("grant_type") != "authorization_code" || str("redirect_uri") != f.RedirectURI {
		writeOAuthErr(w, http.StatusBadRequest, messora.CodeInvalidGrant)
		return
	}
	sum := sha256.Sum256([]byte(str("code_verifier")))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != pc.challenge {
		writeOAuthErr(w, http.StatusBadRequest, messora.CodeInvalidGrant)
		return
	}
	pc.used = true
	g := pc.grant
	for _, n := range g.Numbers {
		if owner, taken := f.numberOwner[n.ID]; taken && owner != g.OrganizationID && !f.AllowSharedNumbers {
			writeOAuthErr(w, http.StatusConflict, messora.CodeNumberInUse)
			return
		}
	}
	c := &Conn{
		ID: uuid.NewString(), Key: "msk_" + randHex(16), Workspace: g.Workspace, OrganizationID: g.OrganizationID,
		Numbers: g.Numbers, Status: "pending", SettingsVersion: 1, Endpoints: map[string]Endpoint{},
	}
	f.conns[c.Key] = c
	writeJSON(w, http.StatusOK, map[string]any{
		"connection_id": c.ID, "api_key": c.Key, "api_base": f.Server.URL + "/api/v1/workspace",
		"workspace": c.Workspace, "organization_id": c.OrganizationID, "scopes": messora.Scopes, "settings_version": c.SettingsVersion,
	})
}

func (f *Fake) activate(w http.ResponseWriter, c *Conn) {
	for _, n := range c.Numbers {
		if owner, taken := f.numberOwner[n.ID]; taken && owner != c.OrganizationID && !f.AllowSharedNumbers {
			writeErr(w, http.StatusConflict, messora.CodeNumberInUse, "number in use")
			return
		}
	}
	// A reconnect replaces the organization's older connection to the
	// same workspace (contract §1).
	for _, old := range f.conns {
		if old != c && old.Status == "active" && old.OrganizationID == c.OrganizationID && old.Workspace.ID == c.Workspace.ID {
			old.Status = "revoked"
			f.queueEvent(old, "connection.revoked", map[string]any{"connection_id": old.ID, "reason": "replaced"})
		}
	}
	c.Status = "active"
	for _, n := range c.Numbers {
		f.numberOwner[n.ID] = c.OrganizationID
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"status": "active"}})
}

// Revoke simulates the workspace disconnecting from Messora's side.
func (f *Fake) Revoke(connectionID, reason string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		if c.ID == connectionID {
			f.queueEvent(c, "connection.revoked", map[string]any{"connection_id": c.ID, "reason": reason})
			f.revoke(c)
		}
	}
}

func (f *Fake) revoke(c *Conn) {
	c.Status = "revoked"
	for _, n := range c.Numbers {
		if f.numberOwner[n.ID] == c.OrganizationID {
			delete(f.numberOwner, n.ID)
		}
	}
}

// UpdateNumbers changes the numbers and settings and queues connection.updated.
func (f *Fake) UpdateNumbers(connectionID string, numbers []messora.Number) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		if c.ID == connectionID {
			c.Numbers = numbers
			c.SettingsVersion++
			f.queueEvent(c, "connection.updated", connectionBody(c))
		}
	}
}

func (f *Fake) auth(w http.ResponseWriter, r *http.Request) *Conn {
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	c, ok := f.conns[key]
	if !ok || c.Status == "revoked" {
		writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid key")
		return nil
	}
	return c
}

func connectionBody(c *Conn) messora.Connection {
	status := c.Status
	nums := append([]messora.Number{}, c.Numbers...)
	return messora.Connection{ConnectionID: c.ID, Status: status, SettingsVersion: c.SettingsVersion, Numbers: nums}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func writeOAuthErr(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"error": code, "error_description": code})
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Challenge computes the S256 challenge of a verifier (tests).
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// DeliverTwice posts every queued event twice, the second round in reverse
// order (at least once, unordered).
func (f *Fake) DeliverTwice() []int {
	f.mu.Lock()
	q := f.queue
	f.queue = nil
	f.mu.Unlock()
	out := []int{}
	for _, d := range q {
		out = append(out, PostSigned(d.url, d.secret, d.body, f.now()))
	}
	for i := len(q) - 1; i >= 0; i-- {
		out = append(out, PostSigned(q[i].url, q[i].secret, q[i].body, f.now()))
	}
	return out
}

// DeliverParallel posts every queued event at the same time. Events that
// failed (5xx) are queued again, as Messora retries them.
func (f *Fake) DeliverParallel() []int {
	f.mu.Lock()
	q := f.queue
	f.queue = nil
	f.mu.Unlock()
	out := make([]int, len(q))
	var wg sync.WaitGroup
	for i, d := range q {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = PostSigned(d.url, d.secret, d.body, f.now())
		}()
	}
	wg.Wait()
	f.mu.Lock()
	for i, code := range out {
		if code >= 500 {
			f.queue = append(f.queue, q[i])
		}
	}
	f.mu.Unlock()
	return out
}
