package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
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
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	f := model.TaskFilter{Limit: q.Limit, Offset: q.Offset, Q: q.Q}
	values := r.URL.Query()
	for _, p := range []struct {
		name string
		dst  **uuid.UUID
	}{{"status", &f.Status}, {"priority", &f.Priority}, {"label", &f.Label}, {"assignee", &f.Assignee}, {"parent", &f.Parent}} {
		raw := values.Get(p.name)
		if p.name == "parent" && raw == "none" {
			f.Root = true
			continue
		}
		if raw == "" {
			continue
		}
		v, err := uuid.Parse(raw)
		if err != nil {
			response.ValidationError(w, r, []response.Detail{{Field: p.name, Message: p.name + " must be a uuid", Code: "invalid"}})
			return
		}
		*p.dst = &v
	}
	org, user := caller(r)
	items, total, err := h.svc.List(r.Context(), org, user, id, f)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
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

func (h *Tasks) record(r *http.Request, action string, id uuid.UUID, payload map[string]any) {
	if h.activity == nil {
		return
	}
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.TaskResource+"."+action, model.TaskResource, &id, payload, r)
}

func writeTaskError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrTaskNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrTaskForbidden):
		response.Forbidden(w, r, "You cannot change tasks of this project")
	case errors.Is(err, model.ErrTaskChanged):
		response.Conflict(w, r, "WORK_TASK_CHANGED", err.Error())
	default:
		writeError(w, r, err)
	}
}
