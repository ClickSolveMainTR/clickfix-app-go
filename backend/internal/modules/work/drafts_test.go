package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestDrafts covers TMS-37 over HTTP: who gets a session, what the collab
// service is told about tokens and lost access, and the stored draft.
func TestDrafts(t *testing.T) {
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
	suffix := uuid.NewString()[:8]
	// lead manages the project, eda edits it, ali only views it.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "eda", "ali", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "draft-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs, orgIDs := map[string]int64{}, map[string]uuid.UUID{}, []int64{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Draft " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgIDs = append(orgIDs, o.ID)
		for _, ref := range []string{name, o.UUID.String()} { // the service only knows the uuid
			orgs[ref], orgUUIDs[ref] = o.ID, o.UUID
		}
	}
	t.Cleanup(func() {
		for _, stmt := range []string{"DELETE FROM outbox_events WHERE organization_id = ANY($1)", "DELETE FROM organizations WHERE id = ANY($1)"} {
			if _, err := pool.Exec(ctx, stmt, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	for _, m := range []string{"lead", "eda", "ali", "outsider"} {
		if _, err := orgSvc.AddMember(ctx, orgUUIDs["a"], users[m].Uuid, "agent"); err != nil {
			t.Fatal(err)
		}
	}
	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: d.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}
	if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil); err != nil {
		t.Fatal(err)
	}
	projects := usecase.NewProjects(pool, q, az, az)
	tasks := usecase.NewTasks(projects)
	key, restricted, title := "DRF", "restricted", "Giriş"
	p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &restricted, OwnerDepartmentUUID: &d.Uuid})
	if err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]string{"eda": authz.Editor, "ali": authz.Viewer} {
		if _, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, p.UUID, users[name].Uuid, model.MemberInput{Role: role}); err != nil {
			t.Fatal(err)
		}
	}
	task, err := tasks.Create(ctx, orgs["a"], users["lead"].ID, p.UUID, model.TaskInput{Title: &title})
	if err != nil {
		t.Fatal(err)
	}

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "test-collab-secret-0123456789abcdef"
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	routes := func(cfg config.CollabConfig, enabled bool) *http.ServeMux {
		mux := http.NewServeMux()
		svc := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: enabled, orgs["b"]: enabled}})
		work.RegisterDraftRoutes(mux, svc, handler.NewDrafts(usecase.NewDrafts(tasks, svc, resolver, cfg), cfg.Secret), tokens, ids, resolver)
		return mux
	}
	on, off := routes(config.CollabConfig{Secret: secret, WSURL: "wss://collab.example.test"}, true), routes(config.CollabConfig{}, true)
	moduleOff := routes(config.CollabConfig{Secret: secret, WSURL: "wss://collab.example.test"}, false)

	send := func(mux *http.ServeMux, req *http.Request, want int, dst any) []byte {
		t.Helper()
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", req.Method, req.URL, rr.Code, want, rr.Body)
		}
		if dst != nil {
			if err := json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}); err != nil {
				t.Fatal(err)
			}
		}
		return rr.Body.Bytes()
	}
	open := func(mux *http.ServeMux, as, org string, want int) (out model.DraftSession) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/work/tasks/"+task.UUID.String()+"/draft-session", nil)
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org)
		var dst any
		if want == 200 {
			dst = &out
		}
		send(mux, req, want, dst)
		return out
	}
	service := func(mux *http.ServeMux, method, path, key string, body any, want int, dst any) []byte {
		t.Helper()
		var r io.Reader
		switch b := body.(type) {
		case []byte:
			r = bytes.NewReader(b)
		case nil:
		default:
			raw, _ := json.Marshal(b)
			r = bytes.NewReader(raw)
		}
		req := httptest.NewRequest(method, "/v1/internal/work/drafts/"+path, r)
		req.Header.Set("X-Collab-Key", key)
		return send(mux, req, want, dst)
	}

	// Only who may edit the description gets a session.
	for as, want := range map[string]int{"lead": 200, "ali": 403, "outsider": 404} {
		open(on, as, "a", want)
	}
	open(on, "admin", "b", 404) // the task of another organization
	open(moduleOff, "lead", "a", 404)
	if s := open(off, "eda", "a", 200); s != (model.DraftSession{}) {
		t.Fatalf("live editing is not set up, got %+v", s)
	}
	s := open(on, "eda", "a", 200)
	if !s.Enabled || s.URL != "wss://collab.example.test" || s.Document != "task:"+orgUUIDs["a"].String()+":"+task.UUID.String() || s.ExpiresAt == nil {
		t.Fatalf("session = %+v", s)
	}

	// The service signs in with its own secret, and never when there is none.
	type obj = map[string]any
	in := obj{"document": s.Document, "token": s.Token}
	service(on, http.MethodPost, "authorize", "", in, 401, nil)
	service(on, http.MethodPost, "authorize", "wrong", in, 401, nil)
	service(off, http.MethodPost, "authorize", "", in, 401, nil)
	service(on, http.MethodGet, "state?document="+s.Document, "", nil, 401, nil)
	service(on, http.MethodPut, "state?document="+s.Document, "", []byte("x"), 401, nil)
	var who model.DraftPerson
	service(on, http.MethodPost, "authorize", secret, in, 200, &who)
	if who.UUID != users["eda"].Uuid || who.Name != "eda T" {
		t.Fatalf("who = %+v", who)
	}

	// Tokens that are not for this document, not ours, or over.
	sign := func(secret, aud, sub, document string, exp time.Time) string {
		raw, err := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, jwtlib.MapClaims{"aud": aud, "sub": sub, "document": document, "exp": exp.Unix()}).SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	eda, soon := users["eda"].Uuid.String(), time.Now().Add(time.Minute)
	other := "task:" + orgUUIDs["b"].String() + ":" + task.UUID.String()
	for name, bad := range map[string]obj{
		"no token":       {"document": s.Document, "token": ""},
		"other document": {"document": other, "token": s.Token},
		"wrong org":      {"document": other, "token": sign(secret, "collab", eda, other, soon)},
		"no document":    {"document": "x", "token": sign(secret, "collab", eda, "x", soon)},
		"other secret":   {"document": s.Document, "token": sign(strings.Repeat("x", 32), "collab", eda, s.Document, soon)},
		"other audience": {"document": s.Document, "token": sign(secret, "x", eda, s.Document, soon)},
		"expired":        {"document": s.Document, "token": sign(secret, "collab", eda, s.Document, time.Now().Add(-time.Minute))},
		"viewer":         {"document": s.Document, "token": sign(secret, "collab", users["ali"].Uuid.String(), s.Document, soon)},
		"nobody":         {"document": s.Document, "token": sign(secret, "collab", uuid.NewString(), s.Document, soon)},
	} {
		t.Run(name, func(t *testing.T) { service(on, http.MethodPost, "authorize", secret, bad, 403, nil) })
	}
	service(moduleOff, http.MethodPost, "authorize", secret, in, 403, nil)

	// The draft is kept as it is, and is not a change of the task.
	state := "state?document=" + s.Document
	service(on, http.MethodGet, state, secret, nil, 204, nil)
	for _, v := range [][]byte{{0, 1, 0xff}, {0, 2}} {
		service(on, http.MethodPut, state, secret, v, 204, nil)
		if got := service(on, http.MethodGet, state, secret, nil, 200, nil); !bytes.Equal(got, v) {
			t.Fatalf("state = %v, want %v", got, v)
		}
	}
	if now, err := tasks.Get(ctx, orgs["a"], users["eda"].ID, task.UUID); err != nil || now.Version != task.Version || now.Description != "" {
		t.Fatalf("task = %+v, %v", now, err)
	}
	service(on, http.MethodPut, state, secret, []byte{}, 400, nil)
	service(on, http.MethodPut, state, secret, make([]byte, model.MaxDraftBytes+1), 413, nil)
	service(on, http.MethodPut, "state?document="+other, secret, []byte("x"), 404, nil)
	service(on, http.MethodGet, "state?document=x", secret, nil, 404, nil)

	// Who lost access is told apart from who still has it.
	still := func() []uuid.UUID {
		t.Helper()
		var out struct{ People []uuid.UUID }
		people := []uuid.UUID{users["lead"].Uuid, users["eda"].Uuid, users["ali"].Uuid, users["outsider"].Uuid, uuid.New()}
		service(on, http.MethodPost, "still-allowed", secret, obj{"document": s.Document, "people": people}, 200, &out)
		return out.People
	}
	if got := still(); !slices.Equal(got, []uuid.UUID{users["lead"].Uuid, users["eda"].Uuid}) {
		t.Fatalf("still allowed = %v", got)
	}
	if _, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, p.UUID, users["eda"].Uuid, model.MemberInput{Role: authz.Viewer}); err != nil {
		t.Fatal(err)
	}
	if got := still(); !slices.Equal(got, []uuid.UUID{users["lead"].Uuid}) {
		t.Fatalf("still allowed = %v", got)
	}
	service(on, http.MethodPost, "authorize", secret, in, 403, nil) // a token from before
	if _, err := pool.Exec(ctx, "UPDATE users SET status = 'disabled' WHERE id = $1", users["lead"].ID); err != nil {
		t.Fatal(err)
	}
	if got := still(); len(got) != 0 {
		t.Fatalf("still allowed = %v", got)
	}

	// A deleted task takes its draft along, and no late store brings it back.
	if _, err := tasks.Delete(ctx, orgs["a"], users["lead"].ID, task.UUID); err != nil {
		t.Fatal(err)
	}
	service(on, http.MethodPut, state, secret, []byte("x"), 404, nil)
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM work_task_drafts WHERE organization_id = $1", orgs["a"]).Scan(&left); err != nil || left != 0 {
		t.Fatalf("drafts left = %d, %v", left, err)
	}
}
