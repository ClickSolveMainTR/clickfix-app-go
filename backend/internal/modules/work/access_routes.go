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

// RegisterAccessRoutes mounts the access of a member (TMS-14). The use case
// limits callers without tenant.work.admin to themselves.
func RegisterAccessRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Access, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	mux.Handle("GET /v1/work/members/{userUuid}/access", middleware.Chain(http.HandlerFunc(h.Member),
		middleware.Authenticate(tokens, loader),
		middleware.RequireOrganization(resolver),
		moduleGate(svc),
		middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
	))
}
