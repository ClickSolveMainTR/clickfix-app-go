package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Goals serves goals (TMS-34).
type Goals struct {
	svc *usecase.Goals
}

// NewGoals builds the handler.
func NewGoals(svc *usecase.Goals) *Goals { return &Goals{svc: svc} }

func goalCaller(r *http.Request) (orgctx.Scope, int64) {
	return orgctx.Must(r.Context()), authctx.MustPrincipal(r.Context()).UserInternal
}

func writeGoalError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrGoalNotFound), errors.Is(err, model.ErrMilestoneNotFound):
		response.NotFound(w, r, err.Error())
	default:
		writeTaskError(w, r, err)
	}
}

// List serves GET /v1/work/goals.
func (h *Goals) List(w http.ResponseWriter, r *http.Request) {
	org, user := goalCaller(r)
	out, err := h.svc.List(r.Context(), org, user)
	if err != nil {
		writeGoalError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Get serves GET /v1/work/goals/{uuid}.
func (h *Goals) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := goalCaller(r)
	out, err := h.svc.Get(r.Context(), org, user, id)
	if err != nil {
		writeGoalError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Create serves POST /v1/work/goals.
func (h *Goals) Create(w http.ResponseWriter, r *http.Request) {
	var in model.GoalInput
	if !decode(w, r, &in) {
		return
	}
	org, user := goalCaller(r)
	out, err := h.svc.Create(r.Context(), org, user, in)
	if err != nil {
		writeGoalError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusCreated, out)
}

// Patch serves PATCH /v1/work/goals/{uuid}.
func (h *Goals) Patch(w http.ResponseWriter, r *http.Request) {
	var in model.GoalInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := goalCaller(r)
	out, err := h.svc.Update(r.Context(), org, user, id, in)
	if err != nil {
		writeGoalError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Delete serves DELETE /v1/work/goals/{uuid}.
func (h *Goals) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := goalCaller(r)
	if err := h.svc.Delete(r.Context(), org, user, id); err != nil {
		writeGoalError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

type goalLink func(ctx context.Context, org orgctx.Scope, user int64, goal, item uuid.UUID, linked bool) error

// link serves PUT and DELETE of one linked task or milestone.
func (h *Goals) link(param string, fn goalLink, linked bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		goal, ok := pathUUID(w, r, "uuid")
		if !ok {
			return
		}
		item, ok := pathUUID(w, r, param)
		if !ok {
			return
		}
		org, user := goalCaller(r)
		if err := fn(r.Context(), org, user, goal, item, linked); err != nil {
			writeGoalError(w, r, err)
			return
		}
		response.JSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
	}
}

// Task links or unlinks a task.
func (h *Goals) Task(linked bool) http.HandlerFunc { return h.link("task_uuid", h.svc.SetTask, linked) }

// Milestone links or unlinks a milestone.
func (h *Goals) Milestone(linked bool) http.HandlerFunc {
	return h.link("milestone_uuid", h.svc.SetMilestone, linked)
}
