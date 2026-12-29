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

// RegisterAccessRequestRoutes mounts requests for access to a project (TMS-62).
// Everybody in the module may ask; the use case says who decides.
func RegisterAccessRequestRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.AccessRequests, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	route := func(pattern string, fn http.HandlerFunc) {
		mux.Handle(pattern, middleware.Chain(fn,
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
		))
	}
	route("POST /v1/work/projects/{uuid}/access-requests", h.Create)
	route("GET /v1/work/access-requests", h.List)
	route("POST /v1/work/access-requests/{uuid}/approve", h.Approve)
	route("POST /v1/work/access-requests/{uuid}/reject", h.Reject)
	route("POST /v1/work/access-requests/{uuid}/cancel", h.Cancel)
}
