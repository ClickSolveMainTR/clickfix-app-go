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

// RegisterMilestoneRoutes mounts milestones (TMS-33). The organization
// permission is the outer gate; the use case decides by the project.
func RegisterMilestoneRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Milestones, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects/{uuid}/milestones", h.List)
	route("POST /v1/work/projects/{uuid}/milestones", h.Create)
	route("GET /v1/work/milestones/{uuid}", h.Get)
	route("PATCH /v1/work/milestones/{uuid}", h.Patch)
	route("DELETE /v1/work/milestones/{uuid}", h.Delete)
	route("PUT /v1/work/tasks/{uuid}/milestone", h.SetTask)
}
