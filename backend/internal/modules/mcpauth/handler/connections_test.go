package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/mcpauth/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/mcpauth/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
)

// viewerRecorder keeps the viewer each call got.
type viewerRecorder struct {
	ConsentService
	got []usecase.Viewer
}

func (r *viewerRecorder) OrganizationGrants(_ context.Context, v usecase.Viewer, _, _ int32) ([]model.OrganizationGrant, int64, error) {
	r.got = append(r.got, v)
	return nil, 0, nil
}

func (r *viewerRecorder) GrantActivity(_ context.Context, v usecase.Viewer, _ uuid.UUID, _, _ int32) ([]model.GrantActivity, int64, error) {
	r.got = append(r.got, v)
	return nil, 0, nil
}

// TMS-71: view=all is for organization admins only; a member's calls are
// always about their own connections.
func TestConnectionsView(t *testing.T) {
	rec := &viewerRecorder{}
	c := NewConsent(rec, nil)
	call := func(perms []string, url string, fn http.HandlerFunc) int {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		ctx := authctx.WithPrincipal(req.Context(), authctx.Principal{UserID: uuid.New(), UserInternal: 5})
		if perms != nil {
			ctx = orgctx.WithScope(ctx, orgctx.Scope{ID: 9, Permissions: perms})
		}
		req = req.WithContext(ctx)
		req.SetPathValue("uuid", uuid.NewString())
		rr := httptest.NewRecorder()
		fn(rr, req)
		return rr.Code
	}
	member := []string{rbac.PermTenantMCPConnect}
	admin := []string{rbac.PermTenantMCPConnect, rbac.PermTenantMCPAdmin}
	if code := call(member, "/v1/tenant/mcp/connections?view=all", c.OrganizationGrants); code != http.StatusForbidden {
		t.Fatalf("member view=all: %d", code)
	}
	if code := call(member, "/v1/tenant/mcp/connections?view=other", c.OrganizationGrants); code != http.StatusUnprocessableEntity && code != http.StatusBadRequest {
		t.Fatalf("unknown view: %d", code)
	}
	if code := call(nil, "/v1/tenant/mcp/connections", c.OrganizationGrants); code != http.StatusUnauthorized {
		t.Fatalf("without an organization: %d", code)
	}
	for _, tc := range []struct {
		perms []string
		url   string
		fn    http.HandlerFunc
		all   bool
	}{
		{member, "/v1/tenant/mcp/connections", c.OrganizationGrants, false},
		{admin, "/v1/tenant/mcp/connections", c.OrganizationGrants, false},
		{admin, "/v1/tenant/mcp/connections?view=all", c.OrganizationGrants, true},
		{member, "/v1/tenant/mcp/connections/x/activity", c.GrantActivity, false},
		{admin, "/v1/tenant/mcp/connections/x/activity", c.GrantActivity, true},
	} {
		rec.got = nil
		if code := call(tc.perms, tc.url, tc.fn); code != http.StatusOK || len(rec.got) != 1 {
			t.Fatalf("%s: %d", tc.url, code)
		}
		if v := rec.got[0]; v.All != tc.all || v.Org != 9 || v.UserID != 5 {
			t.Fatalf("%s as %v: viewer %+v", tc.url, tc.perms, v)
		}
	}
}
