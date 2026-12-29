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

// RegisterUptimeRoutes mounts the Uptime Kuma webhook of a project and the
// history of its monitors (TMS-58). The webhook carries no session; its secret
// is checked instead.
func RegisterUptimeRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Uptime, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects/{uuid}/uptime-webhook", h.Get)
	route("POST /v1/work/projects/{uuid}/uptime-webhook", h.Create)
	route("DELETE /v1/work/projects/{uuid}/uptime-webhook", h.Delete)
	route("GET /v1/work/projects/{uuid}/monitor-events", h.Events)
	mux.HandleFunc("POST /v1/webhooks/work/uptime/{uuid}", h.Receive)
}
