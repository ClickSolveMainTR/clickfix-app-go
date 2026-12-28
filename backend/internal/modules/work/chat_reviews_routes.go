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

// RegisterChatReviewRoutes mounts reviews of work channels (TMS-64). Support
// staff and somebody signed in as another person are kept out: one person
// could be both pairs of eyes. Approving needs a recent step-up.
func RegisterChatReviewRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.ChatReviews, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver, stepUp func(http.Handler) http.Handler) {
	if resolver == nil {
		return
	}
	route := func(pattern string, fn http.HandlerFunc, guards ...func(http.Handler) http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn, append([]func(http.Handler) http.Handler{
			middleware.Authenticate(tokens, loader),
			middleware.RequireOrganization(resolver),
			moduleGate(svc),
			middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
			middleware.RequireTenantPermission(rbac.PermTenantWorkChatReview),
			handler.ChatReviewOwnSession,
		}, guards...)...))
	}
	route("GET /v1/work/chat-reviews/channels", h.Channels)
	route("GET /v1/work/chat-reviews", h.List)
	route("POST /v1/work/chat-reviews", h.Create)
	route("GET /v1/work/chat-reviews/{uuid}", h.Get)
	route("POST /v1/work/chat-reviews/{uuid}/approve", h.Approve, stepUp)
	route("POST /v1/work/chat-reviews/{uuid}/reject", h.Reject)
	route("POST /v1/work/chat-reviews/{uuid}/cancel", h.Cancel)
	route("POST /v1/work/chat-reviews/{uuid}/revoke", h.Revoke)
	route("GET /v1/work/chat-reviews/{uuid}/messages", h.Messages)
	route("POST /v1/work/chat-reviews/{uuid}/messages/{messageUuid}/attachments/{attachmentUuid}/signed-url", h.FileURL)
}
