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

// RegisterConfigRoutes mounts the statuses, labels and priorities of projects,
// departments and the organization (TMS-21). The organization permission is the
// outer gate; the use case decides per scope.
func RegisterConfigRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Config, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/departments/{uuid}/estimation", h.GetEstimation)
	route("PUT /v1/work/departments/{uuid}/estimation", h.PutEstimation)
	route("GET /v1/work/projects/{uuid}/config", h.GetProject)
	route("PUT /v1/work/projects/{uuid}/config/{kind}", h.PutProject)
	route("DELETE /v1/work/projects/{uuid}/config/{kind}", h.DeleteProject)
	route("GET /v1/work/scopes/{scope}/{uuid}/config", h.GetScope)
	route("PUT /v1/work/scopes/{scope}/{uuid}/config/{kind}", h.PutScope)
	route("DELETE /v1/work/scopes/{scope}/{uuid}/config/{kind}", h.DeleteScope)
}
