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

// RegisterCustomerRoutes mounts the customers of a project (TMS-45): the panel
// side for project managers, decided by the use case, and the invitation link,
// where the token is the permission.
func RegisterCustomerRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Customers, portal *handler.Portal, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	panel := func(pattern string, fn http.HandlerFunc) {
		mux.Handle(pattern, middleware.Chain(fn,
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
		))
	}
	panel("GET /v1/work/projects/{uuid}/customers", h.List)
	panel("POST /v1/work/projects/{uuid}/customers", h.Invite)
	panel("POST /v1/work/projects/{uuid}/customers/{customerUuid}/resend", h.Resend)
	panel("DELETE /v1/work/projects/{uuid}/customers/{customerUuid}", h.Delete)

	mux.Handle("GET /v1/work/portal/{organization}/invitations/{token}", middleware.Chain(http.HandlerFunc(h.Preview), portal.Organization, moduleGate(svc)))
	mux.Handle("POST /v1/work/portal/{organization}/invitations/{token}/accept", middleware.Chain(http.HandlerFunc(h.Accept), portal.Organization, moduleGate(svc)))
}
