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

// RegisterPrivacyRoutes mounts the privacy notices and the personal data
// inventory (TMS-82): work admins manage them, every user of the module and
// every customer of the portal reads their own notice.
func RegisterPrivacyRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Privacy, portal *handler.Portal, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	member := func(pattern string, fn http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn,
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
		))
	}
	admin := func(pattern string, fn http.HandlerFunc) {
		member(pattern, middleware.RequireTenantPermission(rbac.PermTenantWorkAdmin)(fn))
	}
	admin("GET /v1/work/privacy/inventory", h.Inventory)
	admin("GET /v1/work/privacy/notices", h.List)
	admin("POST /v1/work/privacy/notices", h.Publish)
	admin("GET /v1/work/privacy/notices/{uuid}/reads", h.Reads)
	member("GET /v1/work/privacy/notice", http.HandlerFunc(h.Current))
	member("POST /v1/work/privacy/notices/{uuid}/read", http.HandlerFunc(h.Read))

	customer := func(pattern string, fn http.HandlerFunc) {
		mux.Handle(pattern, middleware.Chain(fn, portal.Organization, moduleGate(svc), portal.Authenticate))
	}
	customer("GET /v1/work/portal/{organization}/privacy-notice", h.PortalCurrent)
	customer("POST /v1/work/portal/{organization}/privacy-notices/{uuid}/read", h.PortalRead)
}
