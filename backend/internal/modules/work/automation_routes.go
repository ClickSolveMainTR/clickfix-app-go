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

// RegisterAutomationRoutes mounts the automation rules of projects and
// departments (TMS-28). The organization permission is the outer gate; the use
// case asks who manages the scope.
func RegisterAutomationRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Automations, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/scopes/{scope}/{uuid}/automations", h.List)
	route("POST /v1/work/scopes/{scope}/{uuid}/automations", h.Create)
	route("PUT /v1/work/automations/{uuid}", h.Put)
	route("PATCH /v1/work/automations/{uuid}", h.Patch)
	route("DELETE /v1/work/automations/{uuid}", h.Delete)
	route("GET /v1/work/automations/{uuid}/runs", h.Runs)
}
