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

// RegisterGoalRoutes mounts goals (TMS-34). The organization permission is the
// outer gate; the use case decides by the scope of the goal.
func RegisterGoalRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Goals, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/goals", h.List)
	route("POST /v1/work/goals", h.Create)
	route("GET /v1/work/goals/{uuid}", h.Get)
	route("PATCH /v1/work/goals/{uuid}", h.Patch)
	route("DELETE /v1/work/goals/{uuid}", h.Delete)
	route("PUT /v1/work/goals/{uuid}/tasks/{task_uuid}", h.Task(true))
	route("DELETE /v1/work/goals/{uuid}/tasks/{task_uuid}", h.Task(false))
	route("PUT /v1/work/goals/{uuid}/milestones/{milestone_uuid}", h.Milestone(true))
	route("DELETE /v1/work/goals/{uuid}/milestones/{milestone_uuid}", h.Milestone(false))
}
