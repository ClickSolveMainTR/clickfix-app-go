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

// RegisterGitRoutes mounts the repository links of a project and their webhook
// (TMS-54). The webhook carries no session; its signature is checked instead.
func RegisterGitRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Git, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects/{uuid}/repositories", h.List)
	route("POST /v1/work/projects/{uuid}/repositories", h.Link)
	route("DELETE /v1/work/projects/{uuid}/repositories/{repoUuid}", h.Unlink)
	mux.HandleFunc("POST /v1/webhooks/work/git/{uuid}", h.Webhook)
}
