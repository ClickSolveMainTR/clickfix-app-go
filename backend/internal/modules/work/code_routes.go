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

// RegisterCodeRoutes mounts the code map of projects (CF-292). Until the
// organization turns it on every route but the settings answers 404
// WORK_CODE_MAP_DISABLED.
func RegisterCodeRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Code, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/code/settings", h.GetSettings)
	route("PUT /v1/work/code/settings", h.PutSettings)
	route("GET /v1/work/projects/{uuid}/code-map", h.Map)
	route("PUT /v1/work/projects/{uuid}/code-map/repository", h.LinkRepository)
	route("DELETE /v1/work/projects/{uuid}/code-map/repository", h.UnlinkRepository)
	route("POST /v1/work/projects/{uuid}/code-map/extract", h.Extract)
	route("POST /v1/work/projects/{uuid}/code-modules", h.CreateModule)
	route("PATCH /v1/work/code-modules/{uuid}", h.UpdateModule)
	route("DELETE /v1/work/code-modules/{uuid}", h.DeleteModule)
	route("GET /v1/work/tasks/{uuid}/code-module", h.TaskModule)
	route("PUT /v1/work/tasks/{uuid}/code-module", h.SetTaskModule)
	// A request is a conversation: it takes the permissions of the inbox too.
	inbox := middleware.RequireTenantPermission(rbac.PermTenantConversationsRead)
	route("GET /v1/work/requests/{uuid}/code-module", h.RequestModule, inbox)
	route("PUT /v1/work/requests/{uuid}/code-module", h.SetRequestModule, inbox, middleware.RequireTenantPermission(rbac.PermTenantConversationsManage))
}
