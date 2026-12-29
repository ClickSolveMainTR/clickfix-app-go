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

// Milestones serves the milestones of projects (TMS-33).
type Milestones struct {
	svc      *usecase.Milestones
	activity *activity.Recorder
}

// NewMilestones builds the handler.
func NewMilestones(svc *usecase.Milestones, rec *activity.Recorder) *Milestones {
	return &Milestones{svc: svc, activity: rec}
}

// List serves GET /v1/work/projects/{uuid}/milestones.
func (h *Milestones) List(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.List(r.Context(), org, user, id)
	if err != nil {
		writeMilestoneError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Get serves GET /v1/work/milestones/{uuid}.
func (h *Milestones) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Get(r.Context(), org, user, id)
	if err != nil {
		writeMilestoneError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Create serves POST /v1/work/projects/{uuid}/milestones.
func (h *Milestones) Create(w http.ResponseWriter, r *http.Request) {
	var in model.MilestoneInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Create(r.Context(), org, user, id, in)
	if err != nil {
		writeMilestoneError(w, r, err)
		return
	}
	h.record(r, "created", out.UUID)
	response.JSON(w, r, http.StatusCreated, out)
}

// Patch serves PATCH /v1/work/milestones/{uuid}.
func (h *Milestones) Patch(w http.ResponseWriter, r *http.Request) {
	var in model.MilestoneInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, changed, err := h.svc.Update(r.Context(), org, user, id, in)
	if err != nil {
		writeMilestoneError(w, r, err)
		return
	}
	if len(changed) > 0 {
		h.record(r, "updated", id)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Delete serves DELETE /v1/work/milestones/{uuid}.
func (h *Milestones) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.Delete(r.Context(), org, user, id); err != nil {
		writeMilestoneError(w, r, err)
		return
	}
	h.record(r, "deleted", id)
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// SetTask serves PUT /v1/work/tasks/{uuid}/milestone.
func (h *Milestones) SetTask(w http.ResponseWriter, r *http.Request) {
	var in model.TaskMilestoneInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	if err := h.svc.SetTask(r.Context(), org, user, id, in); err != nil {
		writeMilestoneError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "updated"})
}

func (h *Milestones) record(r *http.Request, action string, id uuid.UUID) {
	if h.activity == nil {
		return
	}
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.MilestoneResource+"."+action, model.MilestoneResource, &id, nil, r)
}

func writeMilestoneError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, model.ErrMilestoneNotFound) {
		response.NotFound(w, r, err.Error())
		return
	}
	writeTaskError(w, r, err)
}
