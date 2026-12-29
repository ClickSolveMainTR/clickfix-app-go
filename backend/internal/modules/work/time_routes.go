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

// RegisterTimeRoutes mounts time tracking (TMS-31). The organization
// permission is the outer gate; the use case decides by the project.
func RegisterTimeRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Time, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects/{uuid}/time", h.Project)
	route("GET /v1/work/tasks/{uuid}/time", h.Task)
	route("POST /v1/work/tasks/{uuid}/time", h.Add)
	route("POST /v1/work/tasks/{uuid}/timer", h.Start)
	route("GET /v1/work/timer", h.Running)
	route("POST /v1/work/timer/stop", h.Stop)
	route("PATCH /v1/work/time-entries/{uuid}", h.Patch)
	route("DELETE /v1/work/time-entries/{uuid}", h.Delete)
}
