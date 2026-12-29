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

// Automations serves the automation rules of tasks (TMS-28).
type Automations struct {
	svc      *usecase.Automations
	activity *activity.Recorder
}

// NewAutomations builds the handler.
func NewAutomations(svc *usecase.Automations, rec *activity.Recorder) *Automations {
	return &Automations{svc: svc, activity: rec}
}

// List serves GET /v1/work/scopes/{scope}/{uuid}/automations.
func (h *Automations) List(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.List(r.Context(), org, user, r.PathValue("scope"), id)
	h.answer(w, r, http.StatusOK, out, err)
}

// Create serves POST /v1/work/scopes/{scope}/{uuid}/automations.
func (h *Automations) Create(w http.ResponseWriter, r *http.Request) {
	var in model.AutomationInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Create(r.Context(), org, user, r.PathValue("scope"), id, in)
	h.record(r, "created", out.UUID, out.Scope.Type, err)
	h.answer(w, r, http.StatusCreated, out, err)
}

// Put serves PUT /v1/work/automations/{uuid}.
func (h *Automations) Put(w http.ResponseWriter, r *http.Request) {
	var in model.AutomationInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Update(r.Context(), org, user, id, in)
	h.record(r, "updated", id, out.Scope.Type, err)
	h.answer(w, r, http.StatusOK, out, err)
}

// Patch serves PATCH /v1/work/automations/{uuid}.
func (h *Automations) Patch(w http.ResponseWriter, r *http.Request) {
	var in model.AutomationSwitch
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, changed, err := h.svc.Switch(r.Context(), org, user, id, in)
	if changed {
		h.record(r, "updated", id, out.Scope.Type, err)
	}
	h.answer(w, r, http.StatusOK, out, err)
}

// Delete serves DELETE /v1/work/automations/{uuid}.
func (h *Automations) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	scope, err := h.svc.Delete(r.Context(), org, user, id)
	h.record(r, "deleted", id, scope, err)
	h.answer(w, r, http.StatusOK, map[string]string{"status": "deleted"}, err)
}

// Runs serves GET /v1/work/automations/{uuid}/runs.
func (h *Automations) Runs(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Runs(r.Context(), org, user, id)
	h.answer(w, r, http.StatusOK, out, err)
}

func (h *Automations) record(r *http.Request, action string, id uuid.UUID, scope string, err error) {
	if err != nil || h.activity == nil {
		return
	}
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.AutomationResource+"."+action, model.AutomationResource, &id, map[string]any{"scope": scope}, r)
}

func (h *Automations) answer(w http.ResponseWriter, r *http.Request, status int, out any, err error) {
	switch {
	case err == nil:
		response.JSON(w, r, status, out)
	case errors.Is(err, model.ErrAutomationNotFound), errors.Is(err, model.ErrScopeNotFound):
		response.NotFound(w, r, err.Error())
	default:
		writeError(w, r, err)
	}
}
