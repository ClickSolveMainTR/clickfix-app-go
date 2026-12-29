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

// RegisterBreakGlassRoutes mounts break-glass access (TMS-13). Opening needs
// its own permission and a recent step-up; ending does not, so nothing delays
// it. The use case limits the other two to the caller's own access unless they
// have tenant.work.admin.
func RegisterBreakGlassRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.BreakGlass, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver, stepUp func(http.Handler) http.Handler) {
	if resolver == nil {
		return
	}
	route := func(pattern string, fn http.HandlerFunc, guards ...func(http.Handler) http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn, append([]func(http.Handler) http.Handler{
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
		}, guards...)...))
	}
	route("GET /v1/work/break-glass", h.List)
	route("POST /v1/work/break-glass", h.Start, middleware.RequireTenantPermission(rbac.PermTenantWorkBreakGlass), handler.NotImpersonated, stepUp)
	route("POST /v1/work/break-glass/{uuid}/revoke", h.Revoke)
}
