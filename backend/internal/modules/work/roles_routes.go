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

// RegisterRoleRoutes mounts the roles of organizations, departments and teams
// (TMS-8) and the custom roles of departments (TMS-9). The organization permission is the outer gate; the use case decides
// per scope.
func RegisterRoleRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Roles, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/departments/{uuid}/roles", h.ListCustom)
	route("POST /v1/work/departments/{uuid}/roles", h.CreateCustom)
	route("GET /v1/work/departments/{uuid}/roles/meta", h.CustomMeta)
	route("GET /v1/work/roles/{uuid}", h.GetCustom)
	route("PATCH /v1/work/roles/{uuid}", h.PatchCustom)
	route("DELETE /v1/work/roles/{uuid}", h.DeleteCustom)
	route("GET /v1/work/scopes/{scope}/{uuid}/roles", h.List)
	route("PUT /v1/work/scopes/{scope}/{uuid}/roles/{role}/{subject}/{subjectUuid}", h.Put)
	route("DELETE /v1/work/scopes/{scope}/{uuid}/roles/{role}/{subject}/{subjectUuid}", h.Delete)
}
