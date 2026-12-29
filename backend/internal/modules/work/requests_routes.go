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

// RegisterRequestRoutes mounts the requests of projects (TMS-46). In the panel
// they need the permissions of the inbox too: a request is a conversation. In
// the portal the session of the customer is the permission.
func RegisterRequestRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Requests, portal *handler.Portal, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	panel := func(pattern string, fn http.HandlerFunc, guards ...func(http.Handler) http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn, append([]func(http.Handler) http.Handler{
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
			middleware.RequireTenantPermission(rbac.PermTenantConversationsRead),
		}, guards...)...))
	}
	manage := middleware.RequireTenantPermission(rbac.PermTenantConversationsManage)
	panel("GET /v1/work/projects/{uuid}/requests", h.List)
	panel("POST /v1/work/projects/{uuid}/requests", h.Create, manage)
	panel("GET /v1/work/projects/{uuid}/waiting-requests", h.Waiting)
	panel("DELETE /v1/work/requests/{uuid}/waiting", h.Reject, manage)
	panel("GET /v1/work/requests/{uuid}", h.Get)
	panel("PUT /v1/work/requests/{uuid}", h.Put, manage)
	panel("PATCH /v1/work/requests/{uuid}", h.Patch, manage)
	panel("DELETE /v1/work/requests/{uuid}", h.Delete, manage)

	customer := func(pattern string, fn http.HandlerFunc, guards ...func(http.Handler) http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn, append([]func(http.Handler) http.Handler{
			portal.Organization, moduleGate(svc), portal.Authenticate,
		}, guards...)...))
	}
	customer("GET /v1/work/portal/{organization}/projects", h.PortalProjects)
	customer("GET /v1/work/portal/{organization}/projects/{uuid}/requests", h.PortalList)
	customer("GET /v1/work/portal/{organization}/requests/{uuid}", h.PortalGet)
	customer("GET /v1/work/portal/{organization}/requests/{uuid}/messages", h.PortalMessages)
	customer("GET /v1/work/portal/{organization}/projects/{uuid}/request-categories", h.PortalCategories)
	customer("POST /v1/work/portal/{organization}/projects/{uuid}/requests", h.PortalCreate, portal.Throttle("portal-request", 10))
	customer("POST /v1/work/portal/{organization}/requests/{uuid}/messages", h.PortalReply, portal.Throttle("portal-message", 60))
	customer("POST /v1/work/portal/{organization}/requests/{uuid}/attachments/{attachment_uuid}/signed-url", h.PortalFileURL)
}
