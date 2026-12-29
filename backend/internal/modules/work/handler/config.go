package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Config serves statuses, labels and priorities (TMS-21).
type Config struct {
	svc      *usecase.Config
	activity *activity.Recorder
}

// NewConfig builds the handler.
func NewConfig(svc *usecase.Config, rec *activity.Recorder) *Config {
	return &Config{svc: svc, activity: rec}
}

// GetProject serves GET /v1/work/projects/{uuid}/config.
func (h *Config) GetProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	c, err := h.svc.Project(r.Context(), org, user, id)
	h.answer(w, r, c, err)
}

// PutProject serves PUT /v1/work/projects/{uuid}/config/{kind}.
func (h *Config) PutProject(w http.ResponseWriter, r *http.Request) {
	id, in, ok := configInput(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	c, changed, err := h.svc.SetProject(r.Context(), org, user, id, r.PathValue("kind"), in)
	h.finish(w, r, "updated", authz.TypeProject, id, c, changed, err)
}

// DeleteProject serves DELETE /v1/work/projects/{uuid}/config/{kind}.
func (h *Config) DeleteProject(w http.ResponseWriter, r *http.Request) {
	id, in, ok := resetInput(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	c, changed, err := h.svc.ResetProject(r.Context(), org, user, id, r.PathValue("kind"), in)
	h.finish(w, r, "reset", authz.TypeProject, id, c, changed, err)
}

// GetScope serves GET /v1/work/scopes/{scope}/{uuid}/config.
func (h *Config) GetScope(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	c, err := h.svc.Scope(r.Context(), orgctx.Must(r.Context()), user, r.PathValue("scope"), id)
	h.answer(w, r, c, err)
}

// PutScope serves PUT /v1/work/scopes/{scope}/{uuid}/config/{kind}.
func (h *Config) PutScope(w http.ResponseWriter, r *http.Request) {
	id, in, ok := configInput(w, r)
	if !ok {
		return
	}
	_, user := caller(r)
	scope := r.PathValue("scope")
	c, changed, err := h.svc.SetScope(r.Context(), orgctx.Must(r.Context()), user, scope, id, r.PathValue("kind"), in)
	h.finish(w, r, "updated", scope, id, c, changed, err)
}

// DeleteScope serves DELETE /v1/work/scopes/{scope}/{uuid}/config/{kind}.
func (h *Config) DeleteScope(w http.ResponseWriter, r *http.Request) {
	id, in, ok := resetInput(w, r)
	if !ok {
		return
	}
	_, user := caller(r)
	scope := r.PathValue("scope")
	c, changed, err := h.svc.ResetScope(r.Context(), orgctx.Must(r.Context()), user, scope, id, r.PathValue("kind"), in)
	h.finish(w, r, "reset", scope, id, c, changed, err)
}

// GetEstimation serves GET /v1/work/departments/{uuid}/estimation.
func (h *Config) GetEstimation(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	e, err := h.svc.Estimation(r.Context(), orgctx.Must(r.Context()), user, id)
	h.answerEstimation(w, r, e, err)
}

// PutEstimation serves PUT /v1/work/departments/{uuid}/estimation.
func (h *Config) PutEstimation(w http.ResponseWriter, r *http.Request) {
	var in model.EstimationInput
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	e, changed, err := h.svc.SetEstimation(r.Context(), orgctx.Must(r.Context()), user, id, in)
	if err == nil && changed && h.activity != nil {
		h.activity.Record(r.Context(), &user, model.ConfigResource+".updated", model.ConfigResource, &id, map[string]any{"scope": authz.TypeDepartment, "kind": "estimation"}, r)
	}
	h.answerEstimation(w, r, e, err)
}

func (h *Config) answerEstimation(w http.ResponseWriter, r *http.Request, e model.Estimation, err error) {
	switch {
	case err == nil:
		response.JSON(w, r, http.StatusOK, e)
	case errors.Is(err, model.ErrScopeNotFound):
		response.NotFound(w, r, err.Error())
	default:
		writeError(w, r, err)
	}
}

func configInput(w http.ResponseWriter, r *http.Request) (uuid.UUID, model.ConfigSetInput, bool) {
	var in model.ConfigSetInput
	id, ok := pathUUID(w, r, "uuid")
	ok = ok && decode(w, r, &in)
	return id, in, ok
}

func resetInput(w http.ResponseWriter, r *http.Request) (uuid.UUID, model.ConfigResetInput, bool) {
	var in model.ConfigResetInput
	id, ok := pathUUID(w, r, "uuid")
	ok = ok && decodeOptional(w, r, &in)
	return id, in, ok
}

// finish answers a change and records it when something changed.
func (h *Config) finish(w http.ResponseWriter, r *http.Request, action, scope string, id uuid.UUID, c model.Config, changed bool, err error) {
	if err == nil && changed && h.activity != nil {
		_, user := caller(r)
		h.activity.Record(r.Context(), &user, model.ConfigResource+"."+action, model.ConfigResource, &id, map[string]any{"scope": scope, "kind": r.PathValue("kind")}, r)
	}
	h.answer(w, r, c, err)
}

func (h *Config) answer(w http.ResponseWriter, r *http.Request, c model.Config, err error) {
	switch {
	case err == nil:
		response.JSON(w, r, http.StatusOK, c)
	case errors.Is(err, model.ErrScopeNotFound), errors.Is(err, model.ErrConfigKindNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrConfigChanged):
		response.Conflict(w, r, "WORK_CONFIG_CHANGED", err.Error())
	case errors.Is(err, model.ErrConfigRequired):
		response.Conflict(w, r, "WORK_CONFIG_REQUIRED", err.Error())
	default:
		writeError(w, r, err)
	}
}
