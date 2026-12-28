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

// RegisterDraftRoutes mounts live editing of descriptions (TMS-37) and wiki
// pages (TMS-38). The /v1/internal routes are for the collab service only; the
// BFF does not proxy them.
func RegisterDraftRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Drafts, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	for pattern, open := range map[string]http.HandlerFunc{
		"POST /v1/work/tasks/{uuid}/draft-session": h.Open,
		"POST /v1/work/pages/{uuid}/draft-session": h.OpenPage,
	} {
		mux.Handle(pattern, middleware.Chain(open,
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
		))
	}
	mux.HandleFunc("POST /v1/internal/work/drafts/authorize", h.Service(h.Authorize))
	mux.HandleFunc("POST /v1/internal/work/drafts/still-allowed", h.Service(h.StillAllowed))
	mux.HandleFunc("GET /v1/internal/work/drafts/state", h.Service(h.Load))
	mux.HandleFunc("PUT /v1/internal/work/drafts/state", h.Service(h.Store))
}
