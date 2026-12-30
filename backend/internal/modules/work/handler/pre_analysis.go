package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// PreAnalyses serves the pre-analysis of requests (CF-293).
type PreAnalyses struct {
	svc      *usecase.PreAnalyses
	activity *activity.Recorder
}

// NewPreAnalyses builds the handler.
func NewPreAnalyses(svc *usecase.PreAnalyses, rec *activity.Recorder) *PreAnalyses {
	return &PreAnalyses{svc: svc, activity: rec}
}

// GetSettings serves GET /v1/work/projects/{uuid}/pre-analysis.
func (h *PreAnalyses) GetSettings(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Settings(r.Context(), org, user, id)
	if err != nil {
		writePreAnalysisError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// PutSettings serves PUT /v1/work/projects/{uuid}/pre-analysis.
func (h *PreAnalyses) PutSettings(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.PreAnalysisSettingsInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, changed, err := h.svc.SaveSettings(r.Context(), org, user, id, in)
	if err != nil {
		writePreAnalysisError(w, r, err)
		return
	}
	if changed && h.activity != nil {
		h.activity.Record(r.Context(), &user, model.Resource+".pre_analysis_set", model.Resource, &id, map[string]any{"enabled": out.Enabled}, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Of serves GET /v1/work/requests/{uuid}/pre-analysis.
func (h *PreAnalyses) Of(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	out, err := h.svc.Of(r.Context(), orgctx.Must(r.Context()), user, id)
	if err != nil {
		writePreAnalysisError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Generate serves POST /v1/work/requests/{uuid}/pre-analysis.
func (h *PreAnalyses) Generate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	out, err := h.svc.Generate(r.Context(), orgctx.Must(r.Context()), user, id)
	if err != nil {
		writePreAnalysisError(w, r, err)
		return
	}
	h.record(r, user, "pre_analysis_generated", id, out)
	response.JSON(w, r, http.StatusOK, out)
}

// Edit serves PATCH /v1/work/requests/{uuid}/pre-analysis.
func (h *PreAnalyses) Edit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.PreAnalysisInput
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	out, err := h.svc.Edit(r.Context(), orgctx.Must(r.Context()), user, id, in)
	if err != nil {
		writePreAnalysisError(w, r, err)
		return
	}
	h.record(r, user, "pre_analysis_edited", id, out)
	response.JSON(w, r, http.StatusOK, out)
}

// Reject serves POST /v1/work/requests/{uuid}/pre-analysis/reject.
func (h *PreAnalyses) Reject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	out, err := h.svc.Reject(r.Context(), orgctx.Must(r.Context()), user, id)
	if err != nil {
		writePreAnalysisError(w, r, err)
		return
	}
	h.record(r, user, "pre_analysis_rejected", id, out)
	response.JSON(w, r, http.StatusOK, out)
}

// OfTask serves GET /v1/work/tasks/{uuid}/pre-analyses.
func (h *PreAnalyses) OfTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	out, err := h.svc.OfTask(r.Context(), orgctx.Must(r.Context()), user, id)
	if err != nil {
		writePreAnalysisError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// record mirrors the audit entry of the request in the activity log.
func (h *PreAnalyses) record(r *http.Request, user int64, action string, request uuid.UUID, out model.PreAnalysis) {
	if h.activity != nil {
		h.activity.Record(r.Context(), &user, model.RequestResource+"."+action, model.RequestResource, &request, map[string]any{"analysis_uuid": out.UUID.String()}, r)
	}
}

func writePreAnalysisError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrPreAnalysisDisabled):
		response.RecordFailure(w, err)
		response.Error(w, r, http.StatusConflict, "WORK_PRE_ANALYSIS_DISABLED", err.Error())
	case errors.Is(err, model.ErrPreAnalysisNotFound):
		response.RecordFailure(w, err)
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrPreAnalysisRunning):
		response.RecordFailure(w, err)
		response.Error(w, r, http.StatusConflict, "WORK_PRE_ANALYSIS_RUNNING", err.Error())
	default:
		writeRequestsError(w, r, err)
	}
}
