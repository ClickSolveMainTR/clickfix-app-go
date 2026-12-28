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

// RegisterAIRoutes mounts the AI rules of the organization and what they mean
// for a project (TMS-72). The organization permission is the outer gate; the use
// case decides the rest.
func RegisterAIRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.AI, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/ai/settings", h.GetSettings)
	route("PUT /v1/work/ai/settings", h.PutSettings)
	route("GET /v1/work/projects/{uuid}/ai", h.GetProject)
	route("POST /v1/work/projects/{uuid}/estimate-suggestion", h.SuggestEstimate)
	// The permissions a change of the request takes.
	route("POST /v1/work/requests/{uuid}/label-suggestion", h.SuggestRequestLabels,
		middleware.RequireTenantPermission(rbac.PermTenantConversationsRead), middleware.RequireTenantPermission(rbac.PermTenantConversationsManage))
	// Summaries only read (TMS-73).
	route("POST /v1/work/tasks/{uuid}/summary", h.SummarizeTask)
	route("POST /v1/work/requests/{uuid}/summary", h.SummarizeRequest, middleware.RequireTenantPermission(rbac.PermTenantConversationsRead))
	route("POST /v1/tenant/work/channels/{uuid}/messages/{messageUuid}/summary", h.SummarizeChannelThread)
}
