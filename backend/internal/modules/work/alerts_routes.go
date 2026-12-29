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

// RegisterAlertRoutes mounts the alarms about suspicious access (TMS-86) for
// whoever may read the audit log. Changing a rule can hide what somebody does,
// so it also needs a recent step-up in the member's own session.
func RegisterAlertRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Alerts, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver, stepUp func(http.Handler) http.Handler) {
	if resolver == nil {
		return
	}
	route := func(pattern string, fn http.HandlerFunc, guards ...func(http.Handler) http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn, append([]func(http.Handler) http.Handler{
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAdmin),
			middleware.RequireTenantPermission(rbac.PermTenantAuditRead),
		}, guards...)...))
	}
	route("GET /v1/work/alerts", h.List)
	route("POST /v1/work/alerts/{uuid}/acknowledge", h.Acknowledge)
	route("GET /v1/work/alert-rules", h.Rules)
	route("PUT /v1/work/alert-rules/{rule}", h.SetRule, handler.NotImpersonated, stepUp)
}
