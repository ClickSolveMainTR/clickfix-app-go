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

// RegisterOutageRoutes mounts the outage request setting of a project (TMS-59).
// It chooses an inbox and a contact, so it needs the permissions of the inbox
// as the requests themselves do.
func RegisterOutageRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Outages, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	route := func(pattern string, fn http.HandlerFunc) {
		mux.Handle(pattern, middleware.Chain(fn,
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
			middleware.RequireTenantPermission(rbac.PermTenantConversationsRead),
			middleware.RequireTenantPermission(rbac.PermTenantConversationsManage),
			// The setting chooses an inbox, as the mailbox of a project does.
			middleware.RequireTenantPermission(rbac.PermTenantChannelsManage),
		))
	}
	route("GET /v1/work/projects/{uuid}/outage-requests", h.Get)
	route("PUT /v1/work/projects/{uuid}/outage-requests", h.Put)
	route("DELETE /v1/work/projects/{uuid}/outage-requests", h.Delete)
}
