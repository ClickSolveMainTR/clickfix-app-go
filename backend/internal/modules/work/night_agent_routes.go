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

// RegisterNightAgentRoutes mounts the night agent of projects (CF-295). A
// project turns it on; until then nothing runs. The result route is for the
// customer's GitHub Actions workflow: the run's own token is its only key.
func RegisterNightAgentRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.NightAgents, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects/{uuid}/night-agent", h.GetSettings)
	route("PUT /v1/work/projects/{uuid}/night-agent", h.PutSettings)
	route("GET /v1/work/projects/{uuid}/night-agent/runs", h.Runs)
	mux.HandleFunc("POST /v1/work/night-agent/runs/{uuid}/result", h.Report)
}
