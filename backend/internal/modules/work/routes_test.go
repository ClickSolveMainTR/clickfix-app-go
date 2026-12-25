package work_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
)

type stubLoader struct{}

func (stubLoader) LoadPrincipal(_ *http.Request, _ jwt.Claims) (authctx.Principal, error) {
	return authctx.Principal{UserID: uuid.New(), UserInternal: 42}, nil
}

type stubResolver struct {
	scopes map[string]orgctx.Scope
}

func (s stubResolver) Resolve(_ context.Context, ref string, userID int64) (orgctx.Scope, error) {
	if userID != 42 {
		return orgctx.Scope{}, orgctx.ErrNotMember
	}
	sc, ok := s.scopes[ref]
	if !ok {
		return orgctx.Scope{}, orgctx.ErrNotMember
	}
	return sc, nil
}

type stubEntitlements struct {
	enabled map[int64]bool
}

func (s stubEntitlements) Require(_ context.Context, org int64, key string) error {
	if key == model.Feature && s.enabled[org] {
		return nil
	}
	return &entitlement.Error{Code: entitlement.CodeFeatureRequired, Feature: key}
}

func (s stubEntitlements) CheckLimit(context.Context, int64, string, int64, int64) (entitlement.Decision, error) {
	return entitlement.Decision{}, nil
}

func (s stubEntitlements) RequireWritable(context.Context, int64) error { return nil }

func TestWorkRouteOrganizationIsolation(t *testing.T) {
	t.Parallel()
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	access, _, err := tokens.IssueAccess(jwt.AccessInput{UserID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}

	orgEnabled := orgctx.Scope{
		ID: 1, UUID: uuid.New(), Slug: "alpha", Name: "Alpha", Status: orgctx.StatusActive,
		MemberRole: orgctx.RoleMember, Permissions: []string{rbac.PermTenantWorkAccess},
	}
	orgDisabled := orgctx.Scope{
		ID: 2, UUID: uuid.New(), Slug: "beta", Name: "Beta", Status: orgctx.StatusActive,
		MemberRole: orgctx.RoleMember, Permissions: []string{rbac.PermTenantWorkAccess},
	}
	orgNoPermEnabled := orgctx.Scope{
		ID: 1, UUID: orgEnabled.UUID, Slug: "alpha-noperm", Name: "Alpha", Status: orgctx.StatusActive,
		MemberRole: orgctx.RoleViewer, Permissions: []string{},
	}
	orgNoPermDisabled := orgctx.Scope{
		ID: 2, UUID: orgDisabled.UUID, Slug: "beta-noperm", Name: "Beta", Status: orgctx.StatusActive,
		MemberRole: orgctx.RoleViewer, Permissions: []string{},
	}

	resolver := stubResolver{
		scopes: map[string]orgctx.Scope{
			"alpha":        orgEnabled,
			"beta":         orgDisabled,
			"alpha-noperm": orgNoPermEnabled,
			"beta-noperm":  orgNoPermDisabled,
		},
	}

	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{1: true}})
	work.RegisterRoutes(mux, svc, nil, tokens, stubLoader{}, resolver)

	do := func(org string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/work", nil)
		req.Header.Set("Authorization", "Bearer "+access)
		if org != "" {
			req.Header.Set(orgctx.HeaderName, org)
		}
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}

	rr := do("alpha")
	if rr.Code != http.StatusOK {
		t.Fatalf("enabled org status = %d: %s", rr.Code, rr.Body.String())
	}
	var body struct {
		Success bool           `json:"success"`
		Data    model.Overview `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Success || body.Data.OrganizationUUID != orgEnabled.UUID || body.Data.OrganizationSlug != "alpha" || body.Data.Module != "work" || !body.Data.Enabled {
		t.Fatalf("unexpected body: %s", rr.Body.String())
	}

	// Disabled organization must receive 404 (not 403), even with permission.
	if rr := do("beta"); rr.Code != http.StatusNotFound {
		t.Fatalf("disabled org status = %d, want 404: %s", rr.Code, rr.Body.String())
	}

	// Gate runs before permission check: disabled org without permission still gets 404.
	if rr := do("beta-noperm"); rr.Code != http.StatusNotFound {
		t.Fatalf("disabled org without perm status = %d, want 404: %s", rr.Code, rr.Body.String())
	}

	// Enabled org without tenant.work.access gets 403.
	if rr := do("alpha-noperm"); rr.Code != http.StatusForbidden {
		t.Fatalf("enabled org without perm status = %d, want 403: %s", rr.Code, rr.Body.String())
	}
}

func TestWorkRouteNilEngineFailsClosed(t *testing.T) {
	t.Parallel()
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	access, _, err := tokens.IssueAccess(jwt.AccessInput{UserID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	scope := orgctx.Scope{
		ID: 1, UUID: uuid.New(), Slug: "alpha", Name: "Alpha", Status: orgctx.StatusActive,
		MemberRole: orgctx.RoleOwner, Permissions: []string{rbac.PermTenantWorkAccess},
	}
	mux := http.NewServeMux()
	work.RegisterRoutes(mux, usecase.New(nil), nil, tokens, stubLoader{}, stubResolver{scopes: map[string]orgctx.Scope{"alpha": scope}})

	req := httptest.NewRequest(http.MethodGet, "/v1/work", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set(orgctx.HeaderName, "alpha")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("nil engine status = %d, want 404", rr.Code)
	}
}

func TestWorkRouteNilResolverRegistersNothing(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	work.RegisterRoutes(mux, usecase.New(nil), nil, nil, nil, nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/v1/work", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rr.Code)
	}
}
