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

// RegisterCalendarRoutes mounts the calendar (TMS-35). The organization
// permission is the outer gate; the use case shows only the caller's projects.
func RegisterCalendarRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Calendar, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	mux.Handle("GET /v1/work/calendar", middleware.Chain(http.HandlerFunc(h.List),
		middleware.Authenticate(tokens, loader),
		middleware.RequireOrganization(resolver),
		moduleGate(svc),
		middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
	))
}
