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

// RegisterMailboxRoutes mounts the e-mail inboxes of projects and departments
// (TMS-48). The inbox itself is a channel, so its permissions count as well.
func RegisterMailboxRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Mailboxes, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	route := func(pattern string, fn http.HandlerFunc, guards ...func(http.Handler) http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn, append([]func(http.Handler) http.Handler{
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
		}, guards...)...))
	}
	route("GET /v1/work/projects/{uuid}/mailboxes", h.List)
	route("GET /v1/work/mailboxes/{uuid}", h.Get, middleware.RequireTenantPermission(rbac.PermTenantChannelsRead))
	route("PUT /v1/work/mailboxes/{uuid}", h.Put, middleware.RequireTenantPermission(rbac.PermTenantChannelsManage))
}
