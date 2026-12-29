package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/mcpauth/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// viewer is the signed-in member in the organization of the request: an
// admin (rbac.PermTenantMCPAdmin: tenant.settings.write) may see and revoke
// every member's connections.
func viewer(r *http.Request) (usecase.Viewer, bool) {
	p, ok := authctx.PrincipalFrom(r.Context())
	scope, inOrg := orgctx.From(r.Context())
	if !ok || !inOrg || p.UserInternal <= 0 {
		return usecase.Viewer{}, false
	}
	return usecase.Viewer{Actor: usecase.Actor{UserID: p.UserInternal, Request: r}, Org: scope.ID, All: scope.Has(rbac.PermTenantMCPAdmin)}, true
}

// OrganizationGrants serves GET /v1/tenant/mcp/connections: the member's own
// connections in the organization; view=all lists every member's (admin).
func (c *Consent) OrganizationGrants(w http.ResponseWriter, r *http.Request) {
	v, ok := viewer(r)
	if !ok {
		response.Unauthorized(w, r, "Authentication is required")
		return
	}
	switch r.URL.Query().Get("view") {
	case "", "mine":
		v.All = false
	case "all":
		if !v.All {
			response.Forbidden(w, r, "Only organization admins see every member's connections")
			return
		}
	default:
		response.ValidationError(w, r, []response.Detail{{Field: "view", Message: "mine or all", Code: "invalid"}})
		return
	}
	q := apiquery.Parse(r.URL.Query())
	items, total, err := c.svc.OrganizationGrants(r.Context(), v, q.Limit, q.Offset)
	if err != nil {
		c.writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// GrantActivity serves GET /v1/tenant/mcp/connections/{uuid}/activity: what
// the agent of a connection did. A member reads their own; an admin any.
func (c *Consent) GrantActivity(w http.ResponseWriter, r *http.Request) {
	v, ok := viewer(r)
	if !ok {
		response.Unauthorized(w, r, "Authentication is required")
		return
	}
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	q := apiquery.Parse(r.URL.Query())
	items, total, err := c.svc.GrantActivity(r.Context(), v, id, q.Limit, q.Offset)
	if err != nil {
		c.writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// RevokeOrganizationGrant serves DELETE /v1/tenant/mcp/connections/{uuid}.
func (c *Consent) RevokeOrganizationGrant(w http.ResponseWriter, r *http.Request) {
	v, ok := viewer(r)
	if !ok {
		response.Unauthorized(w, r, "Authentication is required")
		return
	}
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	if err := c.svc.RevokeOrganizationGrant(r.Context(), v, id); err != nil {
		c.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
