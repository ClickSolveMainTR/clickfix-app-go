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

// RegisterSubjectRequestRoutes mounts the data subject requests of employees
// (TMS-84). They need the permission of the requests of customers as well as
// that of a work admin.
func RegisterSubjectRequestRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.SubjectRequests, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	admin := func(pattern string, fn http.HandlerFunc) {
		mux.Handle(pattern, middleware.Chain(fn,
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAdmin),
			middleware.RequireTenantPermission(rbac.PermTenantSettingsWrite),
		))
	}
	admin("GET /v1/work/privacy/subjects", h.Subjects)
	admin("GET /v1/work/privacy/requests", h.List)
	admin("POST /v1/work/privacy/requests", h.Create)
	admin("GET /v1/work/privacy/requests/{uuid}/download", h.Download)
}
