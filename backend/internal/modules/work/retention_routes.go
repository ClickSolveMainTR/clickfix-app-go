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

// RegisterRetentionRoutes mounts retention for work admins (TMS-83). Changing
// the periods needs a recent step-up: what they destroy does not come back.
func RegisterRetentionRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Retention, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver, stepUp func(http.Handler) http.Handler) {
	if resolver == nil {
		return
	}
	route := func(pattern string, fn http.HandlerFunc, guards ...func(http.Handler) http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn, append([]func(http.Handler) http.Handler{
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAdmin),
		}, guards...)...))
	}
	route("GET /v1/work/retention", h.Get)
	route("PUT /v1/work/retention", h.Save, stepUp)
	route("GET /v1/work/retention/reports", h.Reports)
}
