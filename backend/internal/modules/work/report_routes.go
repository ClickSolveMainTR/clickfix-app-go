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

// RegisterReportRoutes mounts the reports (TMS-78) and dashboards (TMS-79). The organization
// permission is the outer gate; the use case counts what the caller sees.
func RegisterReportRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Reports, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects/{uuid}/report", h.Project)
	route("GET /v1/work/departments/{uuid}/report", h.Department)
	route("GET /v1/work/projects/{uuid}/dashboard", h.ProjectDashboard)
	route("GET /v1/work/departments/{uuid}/dashboard", h.DepartmentDashboard)
	route("GET /v1/work/projects/{uuid}/dashboard/export", h.ExportProject)
	route("GET /v1/work/departments/{uuid}/dashboard/export", h.ExportDepartment)
}
