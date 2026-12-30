package work

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/middleware"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
)

// RegisterMCPApprovalRoutes mounts the panel side of MCP approvals (TMS-66,
// TMS-70): the person whose MCP connection asked decides, in their own panel
// session. Integrations (the API bridge), support staff and somebody signed
// in as another person are kept out; approving needs a recent step-up.
func RegisterMCPApprovalRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.MCPApprovals, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver, stepUp func(http.Handler) http.Handler) {
	if resolver == nil {
		return
	}
	route := func(pattern string, fn http.HandlerFunc, guards ...func(http.Handler) http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn, append([]func(http.Handler) http.Handler{
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
			handler.MCPApprovalPanelOnly,
		}, guards...)...))
	}
	route("GET /v1/work/mcp-approvals", h.List)
	route("POST /v1/work/mcp-approvals/{uuid}/approve", h.Approve, stepUp)
	route("POST /v1/work/mcp-approvals/{uuid}/reject", h.Reject)
}
