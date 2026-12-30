package organizations_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations"
	orghandler "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/handler"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestOrganizationVerificationIsPlatformOnly (CF-276): a new organization is
// not verified; its own owner cannot verify it through any tenant route or
// the platform route; a platform admin can, and the change is recorded in
// the activity log.
func TestOrganizationVerificationIsPlatformOnly(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	q := db.New(pool)
	suffix := uuid.NewString()[:8]
	var userIDs, orgIDs []int64
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM activity_events WHERE organization_id = ANY($1)", orgIDs)
		_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = ANY($1)", orgIDs)
		_, _ = pool.Exec(bg, "DELETE FROM activity_events WHERE actor_user_id = ANY($1)", userIDs)
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	newUser := func(name string) db.User {
		u, err := q.CreateUser(ctx, db.CreateUserParams{
			Email: name + "-verify-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "Test", Status: "active",
		})
		if err != nil {
			t.Fatal(err)
		}
		userIDs = append(userIDs, u.ID)
		return u
	}
	operator, owner := newUser("operator"), newUser("owner")

	repo := orgrepository.NewPostgres(pool, q)
	orgSvc := orgusecase.New(repo, nil)
	mgmt := orgusecase.NewManagement(orgSvc, repo, orgusecase.ManagementConfig{FrontendURL: "https://app.example.test"})
	h := orghandler.New(orgSvc, activity.NewRecorder(q, nil))
	h.SetManagement(mgmt)
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	loader := permLoader{}
	loader[operator.Uuid] = struct {
		id    int64
		perms []string
	}{operator.ID, []string{rbac.PermPlatformOrganizationsRead, rbac.PermPlatformOrganizationsWrite}}
	loader[owner.Uuid] = struct {
		id    int64
		perms []string
	}{owner.ID, nil}
	mux := http.NewServeMux()
	organizations.RegisterRoutes(mux, h, organizations.PlatformEngineHandlers{}, tokens, loader)
	organizations.RegisterTenantRoutes(mux, h, tokens, loader, orgSvc)

	call := func(as db.User, method, path, orgSlug string, body any) (int, map[string]any) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		access, _, err := tokens.IssueAccess(jwt.AccessInput{UserID: as.Uuid})
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+access)
		if orgSlug != "" {
			req.Header.Set(orgctx.HeaderName, orgSlug)
		}
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		var env struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		return rr.Code, env.Data
	}
	verified := func(id uuid.UUID) bool {
		t.Helper()
		row, err := q.GetOrganizationByUUID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return row.VerifiedAt.Valid || row.VerifiedByUserID.Valid
	}

	code, data := call(operator, http.MethodPost, "/v1/platform/organizations", "", map[string]any{
		"name": "Doğrulama " + suffix, "owner_user_uuid": owner.Uuid,
	})
	if code != http.StatusCreated {
		t.Fatalf("create = %d", code)
	}
	created := data["organization"].(map[string]any)
	orgUUID, slug := uuid.MustParse(created["uuid"].(string)), created["slug"].(string)
	org, _ := orgSvc.GetOrganization(ctx, orgUUID)
	orgIDs = append(orgIDs, org.ID)
	if created["verified"] != false || created["verified_at"] != nil || created["verified_by"] != nil {
		t.Fatalf("new organization is verified: %v", created)
	}

	// The owner holds every tenant permission but cannot verify its own
	// organization: the profile route rejects the fields, the platform
	// route needs platform permissions.
	for _, body := range []map[string]any{
		{"verified": true},
		{"verified_at": time.Now().UTC().Format(time.RFC3339)},
		{"name": "Yeni ad " + suffix, "verified": true},
	} {
		code, _ = call(owner, http.MethodPatch, "/v1/tenant/organization", slug, body)
		if code != http.StatusBadRequest {
			t.Fatalf("owner PATCH %v = %d, want 400", body, code)
		}
	}
	code, _ = call(owner, http.MethodPost, "/v1/platform/organizations/"+orgUUID.String()+"/verification", "", map[string]any{"verified": true})
	if code != http.StatusForbidden {
		t.Fatalf("owner platform verification = %d, want 403", code)
	}
	code, _ = call(owner, http.MethodPost, "/v1/platform/organizations/"+orgUUID.String()+"/verification", slug, map[string]any{"verified": true})
	if code != http.StatusForbidden {
		t.Fatalf("owner platform verification with organization header = %d, want 403", code)
	}
	if verified(orgUUID) {
		t.Fatal("the organization changed its own verification")
	}

	// Platform admin: required field, then on and off.
	code, _ = call(operator, http.MethodPost, "/v1/platform/organizations/"+orgUUID.String()+"/verification", "", map[string]any{})
	if code != http.StatusBadRequest {
		t.Fatalf("missing verified = %d, want 400", code)
	}
	code, data = call(operator, http.MethodPost, "/v1/platform/organizations/"+orgUUID.String()+"/verification", "", map[string]any{"verified": true})
	if code != http.StatusOK || data["verified"] != true || data["verified_at"] == nil {
		t.Fatalf("verify = %d %v", code, data)
	}
	if by, _ := data["verified_by"].(map[string]any); by == nil || by["uuid"] != operator.Uuid.String() {
		t.Fatalf("verified_by = %v", data["verified_by"])
	}
	if !verified(orgUUID) {
		t.Fatal("verification not stored")
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM activity_events
		WHERE action = 'organizations.verification_updated' AND resource_uuid = $1 AND actor_user_id = $2 AND organization_id = $3`,
		orgUUID, operator.ID, org.ID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("activity events = %d, want 1", events)
	}

	// A tenant profile change leaves the mark alone.
	code, _ = call(owner, http.MethodPatch, "/v1/tenant/organization", slug, map[string]any{"name": "Yeni ad " + suffix})
	if code != http.StatusOK || !verified(orgUUID) {
		t.Fatalf("owner rename = %d, verified %v", code, verified(orgUUID))
	}

	code, data = call(operator, http.MethodPost, "/v1/platform/organizations/"+orgUUID.String()+"/verification", "", map[string]any{"verified": false})
	if code != http.StatusOK || data["verified"] != false || data["verified_at"] != nil || data["verified_by"] != nil {
		t.Fatalf("unverify = %d %v", code, data)
	}
	if verified(orgUUID) {
		t.Fatal("verification not cleared")
	}
}
