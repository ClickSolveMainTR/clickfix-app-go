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

// RegisterAccessReviewRoutes mounts the quarterly access reviews (TMS-88). The
// use case says who may do which review; the settings are for work admins.
func RegisterAccessReviewRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.AccessReviews, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	admin := middleware.RequireTenantPermission(rbac.PermTenantWorkAdmin)
	route("GET /v1/work/access-reviews/settings", h.Settings, admin)
	route("PUT /v1/work/access-reviews/settings", h.SaveSettings, admin)
	route("GET /v1/work/access-reviews", h.List)
	route("GET /v1/work/access-reviews/{uuid}", h.Get)
	route("GET /v1/work/access-reviews/{uuid}/people", h.People)
	route("GET /v1/work/access-reviews/{uuid}/people/{userUuid}/access", h.Access)
	route("GET /v1/work/access-reviews/{uuid}/people/{userUuid}/grants", h.Grants)
	route("POST /v1/work/access-reviews/{uuid}/people/{userUuid}/review", h.Review)
}
