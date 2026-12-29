package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Sprints serves the sprints of projects (TMS-32).
type Sprints struct {
	svc      *usecase.Sprints
	activity *activity.Recorder
}

// NewSprints builds the handler.
func NewSprints(svc *usecase.Sprints, rec *activity.Recorder) *Sprints {
	return &Sprints{svc: svc, activity: rec}
}

// List serves GET /v1/work/projects/{uuid}/sprints.
func (h *Sprints) List(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.List(r.Context(), org, user, id)
	if err != nil {
		writeSprintError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Get serves GET /v1/work/sprints/{uuid}.
func (h *Sprints) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Get(r.Context(), org, user, id)
	if err != nil {
		writeSprintError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Create serves POST /v1/work/projects/{uuid}/sprints.
func (h *Sprints) Create(w http.ResponseWriter, r *http.Request) {
	var in model.SprintInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Create(r.Context(), org, user, id, in)
	if err != nil {
		writeSprintError(w, r, err)
		return
	}
	h.record(r, "created", out.UUID)
	response.JSON(w, r, http.StatusCreated, out)
}

// Patch serves PATCH /v1/work/sprints/{uuid}.
func (h *Sprints) Patch(w http.ResponseWriter, r *http.Request) {
	var in model.SprintInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, changed, err := h.svc.Update(r.Context(), org, user, id, in)
	if err != nil {
		writeSprintError(w, r, err)
		return
	}
	if len(changed) > 0 {
		h.record(r, "updated", id)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Delete serves DELETE /v1/work/sprints/{uuid}.
func (h *Sprints) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.Delete(r.Context(), org, user, id); err != nil {
		writeSprintError(w, r, err)
		return
	}
	h.record(r, "deleted", id)
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// Start serves POST /v1/work/sprints/{uuid}/start.
func (h *Sprints) Start(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Start(r.Context(), org, user, id)
	if err != nil {
		writeSprintError(w, r, err)
		return
	}
	h.record(r, "started", id)
	response.JSON(w, r, http.StatusOK, out)
}

// Close serves POST /v1/work/sprints/{uuid}/close.
func (h *Sprints) Close(w http.ResponseWriter, r *http.Request) {
	var in model.SprintCloseInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decodeOptional(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Close(r.Context(), org, user, id, in)
	if err != nil {
		writeSprintError(w, r, err)
		return
	}
	h.record(r, "closed", id)
	response.JSON(w, r, http.StatusOK, out)
}

// SetTask serves PUT /v1/work/tasks/{uuid}/sprint.
func (h *Sprints) SetTask(w http.ResponseWriter, r *http.Request) {
	var in model.TaskSprintInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	if err := h.svc.SetTask(r.Context(), org, user, id, in); err != nil {
		writeSprintError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "updated"})
}

func (h *Sprints) record(r *http.Request, action string, id uuid.UUID) {
	if h.activity == nil {
		return
	}
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.SprintResource+"."+action, model.SprintResource, &id, nil, r)
}

func writeSprintError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrSprintNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrSprintActive):
		response.Conflict(w, r, "WORK_SPRINT_ACTIVE", err.Error())
	case errors.Is(err, model.ErrSprintState):
		response.Conflict(w, r, "WORK_SPRINT_STATE", err.Error())
	case errors.Is(err, model.ErrSprintNoNext):
		response.Conflict(w, r, "WORK_SPRINT_NO_NEXT", err.Error())
	default:
		writeTaskError(w, r, err)
	}
}
