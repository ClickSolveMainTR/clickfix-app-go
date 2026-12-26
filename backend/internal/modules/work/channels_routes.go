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

// RegisterChannelRoutes mounts /v1/tenant/work/channels (TMS-39).
func RegisterChannelRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Channels, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/tenant/work/channels", h.List)
	route("POST /v1/tenant/work/channels", h.Open)
	route("GET /v1/tenant/work/channels/available", h.Available)
	route("GET /v1/tenant/work/channels/{uuid}/messages", h.ListMessages)
	route("POST /v1/tenant/work/channels/{uuid}/messages", h.PostMessage)
	route("GET /v1/tenant/work/channels/{uuid}/messages/{messageUuid}/replies", h.ListReplies)
	route("PATCH /v1/tenant/work/channels/{uuid}/messages/{messageUuid}", h.EditMessage)
	route("DELETE /v1/tenant/work/channels/{uuid}/messages/{messageUuid}", h.DeleteMessage)
	route("POST /v1/tenant/work/channels/{uuid}/messages/{messageUuid}/attachments", h.CreateAttachment)
	route("POST /v1/tenant/work/channels/{uuid}/messages/{messageUuid}/attachments/{attachmentUuid}/signed-url", h.CreateAttachmentURL)
	route("POST /v1/tenant/work/channels/{uuid}/read", h.MarkRead)
}
