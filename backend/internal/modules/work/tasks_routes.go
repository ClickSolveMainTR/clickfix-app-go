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

// RegisterTaskRoutes mounts tasks and subtasks (TMS-22). The organization
// permission is the outer gate; the use case decides by the task's project.
func RegisterTaskRoutes(mux *http.ServeMux, svc *usecase.Service, h *handler.Tasks, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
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
	route("GET /v1/work/projects/{uuid}/tasks", h.List)
	route("POST /v1/work/projects/{uuid}/tasks", h.Create)
	route("GET /v1/work/projects/{uuid}/tasks/export", h.Export)
	route("POST /v1/work/projects/{uuid}/tasks/bulk", h.Bulk)
	route("GET /v1/work/projects/{uuid}/task-views", h.ListViews)
	route("POST /v1/work/projects/{uuid}/task-views", h.CreateView)
	route("PATCH /v1/work/projects/{uuid}/task-views/{view_uuid}", h.PatchView)
	route("DELETE /v1/work/projects/{uuid}/task-views/{view_uuid}", h.DeleteView)
	route("GET /v1/work/task-refs", h.ListRefs)
	route("GET /v1/work/message-tasks", h.ListMessageTasks)
	route("GET /v1/work/tasks/{uuid}", h.Get)
	route("PATCH /v1/work/tasks/{uuid}", h.Patch)
	route("DELETE /v1/work/tasks/{uuid}", h.Delete)
	route("PUT /v1/work/tasks/{uuid}/dependencies/{task_uuid}", h.PutDependency)
	route("DELETE /v1/work/tasks/{uuid}/dependencies/{task_uuid}", h.DeleteDependency)
	route("PUT /v1/work/tasks/{uuid}/dispatches/{department_uuid}", h.PutDispatch)
	route("DELETE /v1/work/tasks/{uuid}/dispatches/{department_uuid}", h.DeleteDispatch)
	route("GET /v1/work/dispatched-tasks", h.ListDispatched)
	route("GET /v1/work/my-tasks", h.ListAssigned)
	route("GET /v1/work/tasks/{uuid}/activity", h.ListActivity)
	route("GET /v1/work/tasks/{uuid}/comments", h.ListComments)
	route("POST /v1/work/tasks/{uuid}/comments", h.CreateComment)
	route("PATCH /v1/work/tasks/{uuid}/comments/{comment_uuid}", h.PatchComment)
	route("DELETE /v1/work/tasks/{uuid}/comments/{comment_uuid}", h.DeleteComment)
	route("GET /v1/work/tasks/{uuid}/comments/{comment_uuid}/edits", h.ListCommentEdits)
	route("GET /v1/work/tasks/{uuid}/git-links", h.ListGitLinks)
	route("POST /v1/work/tasks/{uuid}/git-links", h.AddGitLink)
	route("GET /v1/work/tasks/{uuid}/attachments", h.ListAttachments)
	route("POST /v1/work/tasks/{uuid}/attachments", h.CreateAttachment)
	route("POST /v1/work/tasks/{uuid}/attachments/{attachment_uuid}/signed-url", h.CreateAttachmentURL)
	route("DELETE /v1/work/tasks/{uuid}/attachments/{attachment_uuid}", h.DeleteAttachment)
}
