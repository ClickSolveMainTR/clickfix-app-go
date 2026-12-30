package handler

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Tasks serves tasks and subtasks (TMS-22).
type Tasks struct {
	svc      *usecase.Tasks
	activity *activity.Recorder
}

// NewTasks builds the handler.
func NewTasks(svc *usecase.Tasks, rec *activity.Recorder) *Tasks {
	return &Tasks{svc: svc, activity: rec}
}

// List serves GET /v1/work/projects/{uuid}/tasks.
func (h *Tasks) List(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	f, ok := taskFilter(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.List(r.Context(), org, user, id, f)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, f.Limit, f.Offset))
}

// taskFilter reads the filters and the order of the list and the export; on a
// bad one it answers and returns false.
func taskFilter(w http.ResponseWriter, r *http.Request) (f model.TaskFilter, ok bool) {
	q, ok := listQuery(w, r, model.TaskSorts...)
	if !ok {
		return f, false
	}
	f = model.TaskFilter{Limit: q.Limit, Offset: q.Offset, Q: q.Q}
	if len(q.Sort) > 0 {
		f.Sort, f.SortDesc = q.Sort[0].Field, q.Sort[0].Desc
	}
	var parents []uuid.UUID
	for _, p := range []struct {
		name string
		dst  *[]uuid.UUID
	}{{"status", &f.Statuses}, {"priority", &f.Priorities}, {"label", &f.Labels}, {"assignee", &f.Assignees}, {"parent", &parents}} {
		for _, raw := range apiquery.SplitCSV(r.URL.Query().Get(p.name)) {
			switch {
			case p.name == "parent" && raw == "none":
				f.Root = true
				continue
			case p.name == "assignee" && raw == model.AssigneeNone:
				f.Unassigned = true
				continue
			case p.name == "assignee" && raw == model.AssigneeMe:
				f.Assignees = append(f.Assignees, authctx.MustPrincipal(r.Context()).UserID)
				continue
			}
			v, err := uuid.Parse(raw)
			if err != nil || len(*p.dst) == model.MaxTaskFilterValues || (p.name == "parent" && len(parents) == 1) {
				response.ValidationError(w, r, []response.Detail{{Field: p.name, Message: p.name + " must be a uuid, or a list of them where the list allows it", Code: "invalid"}})
				return f, false
			}
			*p.dst = append(*p.dst, v)
		}
	}
	if len(parents) > 0 {
		f.Parent = &parents[0]
	}
	return f, true
}

// ListRefs serves GET /v1/work/task-refs.
func (h *Tasks) ListRefs(w http.ResponseWriter, r *http.Request) {
	org, user := caller(r)
	items, err := h.svc.Refs(r.Context(), org, user, apiquery.SplitCSV(r.URL.Query().Get("codes")))
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// ListMessageTasks serves GET /v1/work/message-tasks (TMS-43).
func (h *Tasks) ListMessageTasks(w http.ResponseWriter, r *http.Request) {
	org, user := caller(r)
	items, err := h.svc.MessageTasks(r.Context(), org, user, apiquery.SplitCSV(r.URL.Query().Get("messages")))
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// AddGitLink serves POST /v1/work/tasks/{uuid}/git-links (CF-294).
func (h *Tasks) AddGitLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.TaskGitLinkInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, added, err := h.svc.AddGitLink(r.Context(), org, user, id, in)
	if errors.Is(err, model.ErrGitRepositoryNotLinked) {
		response.RecordFailure(w, err)
		response.Error(w, r, http.StatusUnprocessableEntity, "WORK_GIT_REPOSITORY_NOT_LINKED", err.Error())
		return
	}
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	status := http.StatusOK
	if added {
		status = http.StatusCreated
		h.record(r, "git_link_added", id, usecase.GitLinkPayload(out))
	}
	response.JSON(w, r, status, out)
}

// ListGitLinks serves GET /v1/work/tasks/{uuid}/git-links (TMS-55).
func (h *Tasks) ListGitLinks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	items, err := h.svc.GitLinks(r.Context(), org, user, id)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// Create serves POST /v1/work/projects/{uuid}/tasks.
func (h *Tasks) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.TaskInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	t, err := h.svc.Create(r.Context(), org, user, id, in)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	h.record(r, "created", t.UUID, map[string]any{"code": t.Code})
	response.JSON(w, r, http.StatusCreated, t)
}

// Get serves GET /v1/work/tasks/{uuid}.
func (h *Tasks) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	t, err := h.svc.Get(r.Context(), org, user, id)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, t)
}

// Patch serves PATCH /v1/work/tasks/{uuid}.
func (h *Tasks) Patch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.TaskInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	t, changed, err := h.svc.Update(r.Context(), org, user, id, in)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	if len(changed) > 0 {
		h.record(r, "updated", id, map[string]any{"code": t.Code, "changed_fields": changed})
	}
	response.JSON(w, r, http.StatusOK, t)
}

// Delete serves DELETE /v1/work/tasks/{uuid}.
func (h *Tasks) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	n, err := h.svc.Delete(r.Context(), org, user, id)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	h.record(r, "deleted", id, map[string]any{"tasks": n})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// PutDependency serves PUT /v1/work/tasks/{uuid}/dependencies/{task_uuid}.
func (h *Tasks) PutDependency(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	other, ok := pathUUID(w, r, "task_uuid")
	if !ok {
		return
	}
	var in model.DependencyInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	t, d, err := h.svc.SetDependency(r.Context(), org, user, id, other, in)
	h.finishDependency(w, r, "dependency_added", id, t, d, err)
}

// DeleteDependency serves DELETE /v1/work/tasks/{uuid}/dependencies/{task_uuid}.
func (h *Tasks) DeleteDependency(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	other, ok := pathUUID(w, r, "task_uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	t, d, err := h.svc.RemoveDependency(r.Context(), org, user, id, other)
	h.finishDependency(w, r, "dependency_removed", id, t, d, err)
}

func (h *Tasks) finishDependency(w http.ResponseWriter, r *http.Request, action string, id uuid.UUID, t model.TaskDetail, d *usecase.Dependency, err error) {
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	if d != nil {
		h.record(r, action, id, map[string]any{"blocker": d.Blocker, "blocked": d.Blocked})
	}
	response.JSON(w, r, http.StatusOK, t)
}

// PutDispatch serves PUT /v1/work/tasks/{uuid}/dispatches/{department_uuid}.
func (h *Tasks) PutDispatch(w http.ResponseWriter, r *http.Request) {
	h.changeDispatch(w, r, "dispatched", h.svc.Dispatch)
}

// DeleteDispatch serves DELETE /v1/work/tasks/{uuid}/dispatches/{department_uuid}.
func (h *Tasks) DeleteDispatch(w http.ResponseWriter, r *http.Request) {
	h.changeDispatch(w, r, "dispatch_withdrawn", h.svc.Withdraw)
}

func (h *Tasks) changeDispatch(w http.ResponseWriter, r *http.Request, action string,
	fn func(ctx context.Context, org, user int64, id, department uuid.UUID) (model.TaskDetail, bool, error),
) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	department, ok := pathUUID(w, r, "department_uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	t, changed, err := fn(r.Context(), org, user, id, department)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	if changed {
		h.record(r, action, id, map[string]any{"code": t.Code, "department_uuid": department})
	}
	response.JSON(w, r, http.StatusOK, t)
}

// ListDispatched serves GET /v1/work/dispatched-tasks.
func (h *Tasks) ListDispatched(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.Dispatched(r.Context(), org, user, q.Limit, q.Offset)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// ListAssigned serves GET /v1/work/my-tasks (CF-289).
func (h *Tasks) ListAssigned(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	values := r.URL.Query()
	f := model.AssignedFilter{Limit: q.Limit, Offset: q.Offset}
	if raw := values.Get("project_uuid"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.ValidationError(w, r, []response.Detail{{Field: "project_uuid", Message: "project_uuid must be a uuid", Code: "invalid"}})
			return
		}
		f.Project = &id
	}
	for _, raw := range apiquery.SplitCSV(values.Get("category")) {
		if !slices.Contains(model.TaskCategories, raw) {
			response.ValidationError(w, r, []response.Detail{{Field: "category", Message: "category must be one of todo, in_progress, in_review, done, cancelled", Code: "invalid"}})
			return
		}
		if !slices.Contains(f.Categories, raw) {
			f.Categories = append(f.Categories, raw)
		}
	}
	org, user := caller(r)
	items, total, err := h.svc.Assigned(r.Context(), org, user, f)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

func (h *Tasks) record(r *http.Request, action string, id uuid.UUID, payload map[string]any) {
	if h.activity == nil {
		return
	}
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.TaskResource+"."+action, model.TaskResource, &id, payload, r)
}

func writeTaskError(w http.ResponseWriter, r *http.Request, err error) {
	var blocked *model.BlockedError
	switch {
	case errors.As(err, &blocked):
		// field is the uuid of the open task, message its code and title.
		details := make([]response.Detail, 0, len(blocked.Tasks))
		for _, t := range blocked.Tasks {
			details = append(details, response.Detail{Field: t.UUID.String(), Message: t.Code + " " + t.Title, Code: "open_blocker"})
		}
		response.ErrorWithDetails(w, r, http.StatusConflict, "WORK_TASK_BLOCKED", err.Error(), details)
	case errors.Is(err, model.ErrTaskNotFound), errors.Is(err, model.ErrCommentNotFound), errors.Is(err, model.ErrAttachmentNotFound), errors.Is(err, model.ErrViewNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrTaskForbidden):
		response.Forbidden(w, r, "You cannot change tasks of this project")
	case errors.Is(err, model.ErrCommentForbidden):
		response.Forbidden(w, r, "You cannot change this comment")
	case errors.Is(err, model.ErrAttachmentForbidden):
		response.Forbidden(w, r, "You cannot delete this file")
	case errors.Is(err, model.ErrQuarantined):
		response.Conflict(w, r, "FILE_QUARANTINED", err.Error())
	case errors.Is(err, model.ErrDispatchForbidden):
		response.Forbidden(w, r, err.Error())
	case errors.Is(err, model.ErrDispatchClosed):
		response.Conflict(w, r, "WORK_TASK_CLOSED", err.Error())
	case errors.Is(err, model.ErrDispatchPrivate):
		response.Conflict(w, r, "WORK_PROJECT_PRIVATE", err.Error())
	case errors.Is(err, model.ErrTaskChanged):
		response.Conflict(w, r, "WORK_TASK_CHANGED", err.Error())
	default:
		writeError(w, r, err)
	}
}
