package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// ListTasks serves GET /v1/work/requests/{uuid}/tasks (TMS-51).
func (h *Requests) ListTasks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	out, err := h.svc.Tasks(r.Context(), requestCaller(r), id)
	h.answerTasks(w, r, http.StatusOK, id, out, nil, err)
}

// OpenTask serves POST /v1/work/requests/{uuid}/tasks.
func (h *Requests) OpenTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.RequestTaskInput
	if !decode(w, r, &in) {
		return
	}
	out, change, err := h.svc.OpenTask(r.Context(), requestCaller(r), id, in)
	if change != nil {
		_, user := caller(r)
		h.activity.Record(r.Context(), &user, model.TaskResource+".created", model.TaskResource, &out.UUID, map[string]any{"code": out.Code, "request_uuid": id.String()}, r)
	}
	h.answerTasks(w, r, http.StatusCreated, id, out, change, err)
}

// PutTask serves PUT /v1/work/requests/{uuid}/tasks/{task_uuid}.
func (h *Requests) PutTask(w http.ResponseWriter, r *http.Request) {
	id, task, ok := requestTaskPath(w, r)
	if !ok {
		return
	}
	out, change, err := h.svc.AddTask(r.Context(), requestCaller(r), id, task)
	h.answerTasks(w, r, http.StatusOK, id, out, change, err)
}

// DeleteTask serves DELETE /v1/work/requests/{uuid}/tasks/{task_uuid}.
func (h *Requests) DeleteTask(w http.ResponseWriter, r *http.Request) {
	id, task, ok := requestTaskPath(w, r)
	if !ok {
		return
	}
	out, change, err := h.svc.RemoveTask(r.Context(), requestCaller(r), id, task)
	h.answerTasks(w, r, http.StatusOK, id, out, change, err)
}

// ListOfTask serves GET /v1/work/tasks/{uuid}/requests.
func (h *Requests) ListOfTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	out, err := h.svc.OfTask(r.Context(), requestCaller(r), id)
	h.answerTasks(w, r, http.StatusOK, id, out, nil, err)
}

// ListRules serves GET /v1/work/projects/{uuid}/request-targets.
func (h *Requests) ListRules(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	items, err := h.svc.Rules(r.Context(), org, user, id)
	h.answerTasks(w, r, http.StatusOK, id, map[string]any{"items": items}, nil, err)
}

// PutRule serves PUT /v1/work/projects/{uuid}/request-targets.
func (h *Requests) PutRule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.RequestRuleInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	items, payload, err := h.svc.SetRule(r.Context(), org, user, id, in)
	if payload != nil {
		h.activity.Record(r.Context(), &user, model.Resource+".request_target_set", model.Resource, &id, payload, r)
	}
	h.answerTasks(w, r, http.StatusOK, id, map[string]any{"items": items}, nil, err)
}

func requestTaskPath(w http.ResponseWriter, r *http.Request) (id, task uuid.UUID, ok bool) {
	if id, ok = pathUUID(w, r, "uuid"); ok {
		task, ok = pathUUID(w, r, "task_uuid")
	}
	return id, task, ok
}

// answerTasks records the change of a request, also when the answer could not
// be read afterwards, and answers.
func (h *Requests) answerTasks(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID, out any, change *model.RequestChange, err error) {
	if change != nil {
		_, user := caller(r)
		h.activity.Record(r.Context(), &user, model.RequestResource+"."+change.Action, model.RequestResource, &id, change.Payload, r)
	}
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	response.JSON(w, r, status, out)
}
