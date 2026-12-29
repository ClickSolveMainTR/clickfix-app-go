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

// RegisterSprintRoutes mounts sprints (TMS-32). The organization permission is
// the outer gate; the use case decides by the project.
func RegisterSprintRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Sprints, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects/{uuid}/sprints", h.List)
	route("POST /v1/work/projects/{uuid}/sprints", h.Create)
	route("GET /v1/work/sprints/{uuid}", h.Get)
	route("PATCH /v1/work/sprints/{uuid}", h.Patch)
	route("DELETE /v1/work/sprints/{uuid}", h.Delete)
	route("POST /v1/work/sprints/{uuid}/start", h.Start)
	route("POST /v1/work/sprints/{uuid}/close", h.Close)
	route("PUT /v1/work/tasks/{uuid}/sprint", h.SetTask)
}
