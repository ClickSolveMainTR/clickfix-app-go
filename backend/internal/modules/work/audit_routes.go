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

// RegisterAuditRoutes mounts the append-only audit log (TMS-11). It names
// private projects and their members, so the audit permission alone is not
// enough: the reader is a work admin too.
func RegisterAuditRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Audit, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	route := func(pattern string, fn http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn,
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAdmin),
			middleware.RequireTenantPermission(rbac.PermTenantAuditRead),
		))
	}
	route("GET /v1/work/audit", http.HandlerFunc(h.List))
	route("GET /v1/work/audit/facets", http.HandlerFunc(h.Facets))
	route("GET /v1/work/audit/verify", http.HandlerFunc(h.Verify))
	route("GET /v1/work/audit/export", middleware.RequireTenantPermission(rbac.PermTenantAuditExport)(http.HandlerFunc(h.Export)))
}
