package work_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/compliance"
	compliancerepo "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/compliance/repository"
	complianceuc "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/compliance/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/supportops"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/storage"
	"github.com/google/uuid"
)

// subjectStore keeps the archives in memory.
type subjectStore struct {
	storage.Driver
	m *storage.Memory
}

func (s subjectStore) Upload(ctx context.Context, f storage.File, key string) error {
	return s.m.Upload(ctx, f, key)
}
func (s subjectStore) Download(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	return s.m.Download(ctx, key)
}
func (s subjectStore) Delete(ctx context.Context, key string) error { return s.m.Delete(ctx, key) }
func (s subjectStore) ListVersions(context.Context, string) ([]storage.VersionInfo, error) {
	return nil, nil
}

func TestSubjectRequestRoutes(t *testing.T) {
	pool, q := auditPool(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	suffix := uuid.NewString()[:8]
	scopes, ids, orgs := orgResolver{}, userLoader{}, map[string]orgctx.Scope{}
	for _, name := range []string{"a", "b", "off"} {
		sc := orgctx.Scope{Slug: "subject-" + name + "-" + suffix, Name: name, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember}
		must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, $2) RETURNING id, uuid", sc.Slug, sc.Name).Scan(&sc.ID, &sc.UUID))
		orgs[name] = sc
		for set, perms := range map[string][]string{
			"full":     {rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin, rbac.PermTenantSettingsWrite},
			"work":     {rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin},
			"settings": {rbac.PermTenantWorkAccess, rbac.PermTenantSettingsWrite},
		} {
			sc.Permissions = perms
			scopes[name+"/"+set] = sc
		}
	}
	a := orgs["a"]
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	users := map[string]db.User{}
	for _, name := range []string{"admin", "ali"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "subject-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "S", Status: "active"})
		must(err)
		users[name], ids[u.Uuid] = u, u.ID
		must(q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: a.ID, UserID: u.ID}))
	}
	token, _, err := tokens.IssueAccess(jwt.AccessInput{UserID: users["admin"].Uuid})
	must(err)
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
	checkAudit(t, a.ID)

	rec := activity.NewRecorder(q, nil)
	compl := &complianceuc.Service{Repo: compliancerepo.New(pool, q), Store: subjectStore{m: storage.NewMemory()}, Activity: rec, DeletionGrace: time.Hour}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{a.ID: true, orgs["b"].ID: true}})
	work.RegisterSubjectRequestRoutes(mux, svc, handler.NewSubjectRequests(compl, rec), tokens, ids, scopes)
	compliance.RegisterRoutes(supportops.Router{Mux: mux, Tokens: tokens, Loader: ids, Resolver: scopes, Activity: rec}, compl)
	send := func(want int, method, path, org, body string, out any) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s as %s = %d, want %d: %.300s", method, path, org, rr.Code, want, rr.Body.String())
		}
		if out != nil {
			must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{out}))
		}
		return rr
	}
	const get, post, requests, subjects = http.MethodGet, http.MethodPost, "/v1/work/privacy/requests", "/v1/work/privacy/subjects"
	body := func(user uuid.UUID, kind string) string {
		return `{"user_uuid":"` + user.String() + `","kind":"` + kind + `","received_on":"2026-12-01"}`
	}
	ali := users["ali"].Uuid

	// Both permissions are needed, and the module.
	for org, code := range map[string]int{"a/work": 403, "a/settings": 403, "off/full": 404} {
		send(code, get, subjects, org, "", nil)
		send(code, get, requests, org, "", nil)
		send(code, post, requests, org, body(ali, "export"), nil)
		send(code, get, requests+"/"+uuid.NewString()+"/download", org, "", nil)
	}
	var people struct {
		Items []complianceuc.EmployeeSubject
	}
	send(200, get, subjects+"?q=ali", "a/full", "", &people)
	if len(people.Items) != 1 || people.Items[0].UUID != ali || !people.Items[0].Member {
		t.Errorf("subjects = %+v", people.Items)
	}
	send(404, post, requests, "b/full", body(ali, "export"), nil)
	send(400, post, requests, "a/full", body(ali, "other"), nil)
	if rr := send(409, post, requests, "a/full", body(ali, "erase"), nil); !strings.Contains(rr.Body.String(), "SUBJECT_IS_MEMBER") {
		t.Error(rr.Body.String())
	}

	var created complianceuc.EmployeeRequest
	send(201, post, requests, "a/full", body(ali, "export"), &created)
	download := requests + "/" + created.UUID.String() + "/download"
	send(404, get, download, "a/full", "", nil) // not ready yet
	must(compl.Process(ctx, a.ID, created.UUID))
	send(404, get, download, "b/full", "", nil)
	rr := send(200, get, download, "a/full", "", nil)
	if rr.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(rr.Body.String(), "PK") {
		t.Errorf("download: %v", rr.Header())
	}
	var page struct {
		Items []complianceuc.EmployeeRequest
		Total int
	}
	send(200, get, requests, "a/full", "", &page)
	if page.Total != 1 || !page.Items[0].Downloadable || page.Items[0].RequestedBy != "admin S" {
		t.Errorf("log = %+v", page)
	}

	// The endpoints of customers need less, so they must not know it.
	customer := "/v1/tenant/compliance/requests"
	send(404, get, customer+"/"+created.UUID.String(), "a/settings", "", nil)
	send(404, get, customer+"/"+created.UUID.String()+"/download", "a/settings", "", nil)
	send(200, get, customer, "a/settings", "", &page)
	if page.Total != 0 {
		t.Errorf("customer log counts %d", page.Total)
	}

	// The chain holds after an erasure.
	_, err = pool.Exec(ctx, "DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", a.ID, users["ali"].ID)
	must(err)
	_, err = pool.Exec(ctx, "INSERT INTO activity_events (organization_id, actor_user_id, action, resource) VALUES ($1, $2, 'test.done', 'test')", a.ID, users["ali"].ID)
	must(err)
	send(201, post, requests, "a/full", body(ali, "erase"), &created)
	// An erasure must not wait for its own locks.
	short, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	must(compl.Process(short, a.ID, created.UUID))
	row, err := q.VerifyWorkAudit(ctx, a.ID)
	must(err)
	if row.BrokenSeq != 0 {
		t.Errorf("the chain is broken at %d", row.BrokenSeq)
	}
}
