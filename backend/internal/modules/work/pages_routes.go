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

// RegisterPageRoutes mounts notes and wiki pages (TMS-38). The organization
// permission is the outer gate; the use case decides by where the page stands.
func RegisterPageRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Pages, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/page-departments", h.Departments)
	route("GET /v1/work/pages", h.List)
	route("POST /v1/work/pages", h.Create)
	route("GET /v1/work/pages/{uuid}", h.Get)
	route("PATCH /v1/work/pages/{uuid}", h.Patch)
	route("DELETE /v1/work/pages/{uuid}", h.Delete)
	route("POST /v1/work/pages/{uuid}/restore", h.Restore)
	route("GET /v1/work/pages/{uuid}/versions", h.Versions)
	route("GET /v1/work/pages/{uuid}/versions/{version}", h.Version)
	route("POST /v1/work/pages/{uuid}/versions/{version}/restore", h.RestoreVersion)
}
