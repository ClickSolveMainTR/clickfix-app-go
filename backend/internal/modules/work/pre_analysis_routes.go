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

// RegisterPreAnalysisRoutes mounts the pre-analysis of requests (CF-293). A
// project turns it on; until then nothing is made and requests have none.
func RegisterPreAnalysisRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.PreAnalyses, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects/{uuid}/pre-analysis", h.GetSettings)
	route("PUT /v1/work/projects/{uuid}/pre-analysis", h.PutSettings)
	// A request is a conversation: it takes the permissions of the inbox too.
	inbox := middleware.RequireTenantPermission(rbac.PermTenantConversationsRead)
	manage := middleware.RequireTenantPermission(rbac.PermTenantConversationsManage)
	route("GET /v1/work/tasks/{uuid}/pre-analyses", h.OfTask, inbox)
	route("GET /v1/work/requests/{uuid}/pre-analysis", h.Of, inbox)
	route("POST /v1/work/requests/{uuid}/pre-analysis", h.Generate, inbox, manage)
	route("PATCH /v1/work/requests/{uuid}/pre-analysis", h.Edit, inbox, manage)
	route("POST /v1/work/requests/{uuid}/pre-analysis/reject", h.Reject, inbox, manage)
}
