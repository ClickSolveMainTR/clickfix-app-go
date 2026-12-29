package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Bulk serves POST /v1/work/projects/{uuid}/tasks/bulk (TMS-26).
func (h *Tasks) Bulk(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.TaskBulkInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	changed, failed, err := h.svc.Bulk(r.Context(), org, user, id, in)
	for _, c := range changed { // also before an error: these are saved
		h.record(r, "updated", c.UUID, map[string]any{"code": c.Code, "changed_fields": c.Fields})
	}
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	for i := range failed {
		failed[i].Code, failed[i].Message = bulkCode(failed[i].Err), failed[i].Err.Error()
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"updated": len(changed), "failed": failed})
}

// bulkCode is the code writeTaskError would answer with.
func bulkCode(err error) string {
	var blocked *model.BlockedError
	switch {
	case errors.As(err, &blocked):
		return "WORK_TASK_BLOCKED"
	case errors.Is(err, model.ErrTaskNotFound):
		return response.CodeNotFound
	case errors.Is(err, model.ErrTaskChanged):
		return "WORK_TASK_CHANGED"
	case errors.Is(err, model.ErrStoryPointsRequired):
		return "WORK_STORY_POINTS_REQUIRED"
	case errors.Is(err, model.ErrTimeRequired):
		return "WORK_TIME_REQUIRED"
	default:
		return response.CodeValidationError
	}
}

// ListViews serves GET /v1/work/projects/{uuid}/task-views.
func (h *Tasks) ListViews(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	items, err := h.svc.Views(r.Context(), org, user, id)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// CreateView serves POST /v1/work/projects/{uuid}/task-views.
func (h *Tasks) CreateView(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.TaskViewInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	v, err := h.svc.CreateView(r.Context(), org, user, id, in)
	h.finishView(w, r, http.StatusCreated, "task_view_created", id, v, err)
}

// PatchView serves PATCH /v1/work/projects/{uuid}/task-views/{view_uuid}.
func (h *Tasks) PatchView(w http.ResponseWriter, r *http.Request) {
	id, view, ok := pathPair(w, r, "view_uuid")
	if !ok {
		return
	}
	// Whether a view is shared does not change.
	var in struct {
		Name    *string                `json:"name"`
		Filters *model.TaskViewFilters `json:"filters"`
	}
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	v, err := h.svc.UpdateView(r.Context(), org, user, id, view, model.TaskViewInput{Name: in.Name, Filters: in.Filters})
	h.finishView(w, r, http.StatusOK, "task_view_updated", id, v, err)
}

// DeleteView serves DELETE /v1/work/projects/{uuid}/task-views/{view_uuid}.
func (h *Tasks) DeleteView(w http.ResponseWriter, r *http.Request) {
	id, view, ok := pathPair(w, r, "view_uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	shared, err := h.svc.DeleteView(r.Context(), org, user, id, view)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	h.recordView(r, "task_view_deleted", id, model.TaskView{UUID: view, Shared: shared})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Tasks) finishView(w http.ResponseWriter, r *http.Request, status int, action string, project uuid.UUID, v model.TaskView, err error) {
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	h.recordView(r, action, project, v)
	response.JSON(w, r, status, v)
}

// recordView records a change of a shared view on its project.
func (h *Tasks) recordView(r *http.Request, action string, project uuid.UUID, v model.TaskView) {
	if h.activity == nil || !v.Shared {
		return
	}
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.Resource+"."+action, model.Resource, &project, map[string]any{"view_uuid": v.UUID}, r)
}
