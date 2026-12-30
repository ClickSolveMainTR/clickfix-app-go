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

// RegisterProjectRoutes mounts /v1/work/projects (TMS-20). The organization
// permission is the outer gate; the use case decides per project.
func RegisterProjectRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Projects, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects", h.List)
	route("POST /v1/work/projects", h.Create)
	route("GET /v1/work/projects/meta", h.Meta)
	route("GET /v1/work/projects/export", h.Export)
	route("GET /v1/work/projects/{uuid}", h.Get)
	route("PATCH /v1/work/projects/{uuid}", h.Patch)
	route("POST /v1/work/projects/{uuid}/archive", h.Archive)
	route("POST /v1/work/projects/{uuid}/unarchive", h.Unarchive)
	route("GET /v1/work/projects/{uuid}/members", h.Members)
	route("PUT /v1/work/projects/{uuid}/members/{userUuid}", h.PutMember)
	route("DELETE /v1/work/projects/{uuid}/members/{userUuid}", h.DeleteMember)
	route("PUT /v1/work/projects/{uuid}/departments", h.PutDepartments)
	route("GET /v1/work/projects/{uuid}/sla-policy", h.GetSLA)
	route("PUT /v1/work/projects/{uuid}/sla-policy", h.PutSLA)
	route("POST /v1/work/projects/{uuid}/environments", h.CreateEnvironment)
	route("PATCH /v1/work/projects/{uuid}/environments/{envUuid}", h.PatchEnvironment)
	route("DELETE /v1/work/projects/{uuid}/environments/{envUuid}", h.DeleteEnvironment)
	route("GET /v1/work/projects/{uuid}/monitors", h.Monitors)
	route("GET /v1/work/projects/{uuid}/monitor-options", h.MonitorOptions)
	route("POST /v1/work/projects/{uuid}/environments/{envUuid}/monitors", h.LinkMonitor)
	route("DELETE /v1/work/projects/{uuid}/monitors/{monitorUuid}", h.UnlinkMonitor)
}
