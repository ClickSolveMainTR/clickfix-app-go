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

// Time serves time tracking (TMS-31).
type Time struct {
	svc      *usecase.Time
	activity *activity.Recorder
}

// NewTime builds the handler.
func NewTime(svc *usecase.Time, rec *activity.Recorder) *Time {
	return &Time{svc: svc, activity: rec}
}

// Task serves GET /v1/work/tasks/{uuid}/time.
func (h *Time) Task(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Task(r.Context(), org, user, id)
	if err != nil {
		writeTimeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Project serves GET /v1/work/projects/{uuid}/time.
func (h *Time) Project(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Project(r.Context(), org, user, id)
	if err != nil {
		writeTimeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Running serves GET /v1/work/timer.
func (h *Time) Running(w http.ResponseWriter, r *http.Request) {
	org, user := caller(r)
	out, err := h.svc.Running(r.Context(), org, user)
	if err != nil {
		writeTimeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Start serves POST /v1/work/tasks/{uuid}/timer.
func (h *Time) Start(w http.ResponseWriter, r *http.Request) {
	var in model.TimerInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decodeOptional(w, r, &in) {
		return
	}
	org, user := caller(r)
	e, err := h.svc.Start(r.Context(), org, user, id, in)
	h.created(w, r, e, err)
}

// Add serves POST /v1/work/tasks/{uuid}/time.
func (h *Time) Add(w http.ResponseWriter, r *http.Request) {
	var in model.TimeInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	e, err := h.svc.Add(r.Context(), org, user, id, in)
	h.created(w, r, e, err)
}

// Stop serves POST /v1/work/timer/stop.
func (h *Time) Stop(w http.ResponseWriter, r *http.Request) {
	org, user := caller(r)
	e, err := h.svc.Stop(r.Context(), org, user)
	if err != nil {
		writeTimeError(w, r, err)
		return
	}
	h.record(r, "updated", e.UUID)
	response.JSON(w, r, http.StatusOK, e)
}

// Patch serves PATCH /v1/work/time-entries/{uuid}.
func (h *Time) Patch(w http.ResponseWriter, r *http.Request) {
	var in model.TimeInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	e, changed, err := h.svc.Update(r.Context(), org, user, id, in)
	if err != nil {
		writeTimeError(w, r, err)
		return
	}
	if len(changed) > 0 {
		h.record(r, "updated", id)
	}
	response.JSON(w, r, http.StatusOK, e)
}

// Delete serves DELETE /v1/work/time-entries/{uuid}.
func (h *Time) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.Delete(r.Context(), org, user, id); err != nil {
		writeTimeError(w, r, err)
		return
	}
	h.record(r, "deleted", id)
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Time) created(w http.ResponseWriter, r *http.Request, e model.TimeEntry, err error) {
	if err != nil {
		writeTimeError(w, r, err)
		return
	}
	h.record(r, "created", e.UUID)
	response.JSON(w, r, http.StatusCreated, e)
}

func (h *Time) record(r *http.Request, action string, id uuid.UUID) {
	if h.activity == nil {
		return
	}
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.TimeResource+"."+action, model.TimeResource, &id, nil, r)
}

func writeTimeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrTimeNotFound), errors.Is(err, model.ErrNoTimer):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrTimeForbidden):
		response.Forbidden(w, r, err.Error())
	case errors.Is(err, model.ErrTimerRunning):
		response.Conflict(w, r, "WORK_TIMER_RUNNING", err.Error())
	case errors.Is(err, model.ErrTimeOverlap):
		response.Conflict(w, r, "WORK_TIME_OVERLAP", err.Error())
	default:
		writeTaskError(w, r, err)
	}
}
