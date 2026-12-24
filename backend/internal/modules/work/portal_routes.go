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

// RegisterPortalRoutes mounts the portal accounts (TMS-44): the panel side,
// where work admins manage them, and the portal side, where the customer signs
// in. The two sides share no authentication: the portal never reads a user's
// token, and the panel never reads a portal token.
func RegisterPortalRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Portal, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	panel := func(pattern string, fn http.HandlerFunc) {
		mux.Handle(pattern, middleware.Chain(fn,
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAdmin),
			// Accounts show the name and address of contacts.
			middleware.RequireTenantPermission(rbac.PermTenantContactsRead),
		))
	}
	panel("GET /v1/work/portal-accounts", h.List)
	panel("POST /v1/work/portal-accounts", h.Create)
	panel("PATCH /v1/work/portal-accounts/{uuid}", h.Patch)
	panel("DELETE /v1/work/portal-accounts/{uuid}", h.Delete)

	mux.Handle("POST /v1/work/portal/{organization}/auth/code", middleware.Chain(http.HandlerFunc(h.RequestCode), h.Organization, moduleGate(svc)))
	mux.Handle("POST /v1/work/portal/{organization}/auth/verify", middleware.Chain(http.HandlerFunc(h.Verify), h.Organization, moduleGate(svc)))
	mux.Handle("POST /v1/work/portal/{organization}/auth/logout", middleware.Chain(http.HandlerFunc(h.Logout), h.Organization, moduleGate(svc), h.Authenticate))
	mux.Handle("GET /v1/work/portal/{organization}/me", middleware.Chain(http.HandlerFunc(h.Me), h.Organization, moduleGate(svc), h.Authenticate))
}
