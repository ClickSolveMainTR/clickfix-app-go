package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// NightAgents serves the night agent of projects (CF-295).
type NightAgents struct {
	svc      *usecase.NightAgents
	activity *activity.Recorder
}

// NewNightAgents builds the handler.
func NewNightAgents(svc *usecase.NightAgents, rec *activity.Recorder) *NightAgents {
	return &NightAgents{svc: svc, activity: rec}
}

// GetSettings serves GET /v1/work/projects/{uuid}/night-agent.
func (h *NightAgents) GetSettings(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Settings(r.Context(), org, user, id)
	if err != nil {
		writeNightAgentError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// PutSettings serves PUT /v1/work/projects/{uuid}/night-agent.
func (h *NightAgents) PutSettings(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.NightAgentSettingsInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, changed, err := h.svc.SaveSettings(r.Context(), org, user, id, in)
	if err != nil {
		writeNightAgentError(w, r, err)
		return
	}
	if changed && h.activity != nil {
		h.activity.Record(r.Context(), &user, model.Resource+".night_agent_set", model.Resource, &id, map[string]any{
			"enabled": out.Enabled, "provider": out.Provider, "max_runs": out.MaxRuns,
			"max_minutes": out.MaxMinutes, "max_cost_cents": out.MaxCostCents,
		}, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Runs serves GET /v1/work/projects/{uuid}/night-agent/runs.
func (h *NightAgents) Runs(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Runs(r.Context(), org, user, id)
	if err != nil {
		writeNightAgentError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Report serves POST /v1/work/night-agent/runs/{uuid}/result: the customer's
// GitHub Actions workflow reports with the run's own token.
func (h *NightAgents) Report(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found || strings.TrimSpace(token) == "" {
		response.Unauthorized(w, r, "missing run token")
		return
	}
	var in model.NightAgentResult
	if !decode(w, r, &in) {
		return
	}
	if err := h.svc.Report(r.Context(), id, strings.TrimSpace(token), in); err != nil {
		if errors.Is(err, model.ErrNightAgentRunNotFound) {
			response.RecordFailure(w, err)
			response.NotFound(w, r, err.Error())
			return
		}
		response.InternalErr(w, r, err, "could not take the report")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeNightAgentError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, model.ErrNightAgentUnavailable) {
		response.RecordFailure(w, err)
		response.Conflict(w, r, "WORK_NIGHT_AGENT_UNAVAILABLE", err.Error())
		return
	}
	writePreAnalysisError(w, r, err)
}
