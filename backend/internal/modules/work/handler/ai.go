package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/apierror"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// AI serves the AI rules of work management (TMS-72).
type AI struct {
	svc      *usecase.AI
	activity *activity.Recorder
}

// NewAI builds the handler.
func NewAI(svc *usecase.AI, rec *activity.Recorder) *AI { return &AI{svc: svc, activity: rec} }

// GetSettings serves GET /v1/work/ai/settings.
func (h *AI) GetSettings(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Settings(r.Context(), orgctx.Must(r.Context()))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// PutSettings serves PUT /v1/work/ai/settings.
func (h *AI) PutSettings(w http.ResponseWriter, r *http.Request) {
	var in model.AISettingsInput
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	org := orgctx.Must(r.Context())
	out, changed, err := h.svc.SaveSettings(r.Context(), org, user, in)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	if changed && h.activity != nil {
		h.activity.Record(r.Context(), &user, model.ConfigResource+".updated", model.ConfigResource, &org.UUID, map[string]any{
			"scope": authz.TypeOrganization, "kind": "ai",
			"enabled": out.Enabled, "customer_data": out.CustomerData, "providers": out.Providers,
		}, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// GetProject serves GET /v1/work/projects/{uuid}/ai.
func (h *AI) GetProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	reason, customerData, err := h.svc.Availability(r.Context(), org, user, id)
	if code := aiCode(err); code != "" {
		reason, err = code, nil
	}
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, model.AIAvailability{Available: reason == "", Reason: reason, CustomerData: customerData})
}

// aiCode is the error code of a rule of work management, "" for other errors.
func aiCode(err error) string {
	switch {
	case errors.Is(err, model.ErrAIDisabled):
		return "WORK_AI_DISABLED"
	case errors.Is(err, model.ErrAIProjectDisabled):
		return "WORK_AI_PROJECT_DISABLED"
	case errors.Is(err, model.ErrAICustomerData):
		return "WORK_AI_CUSTOMER_DATA_DISABLED"
	case errors.Is(err, ai.ErrProviderNotApproved):
		return "WORK_AI_PROVIDER_NOT_APPROVED"
	}
	return ""
}

// writeAIError answers errors of usecase.AI, also for the routes that run it.
func writeAIError(w http.ResponseWriter, r *http.Request, err error) {
	if !answeredAIError(w, r, err) {
		writeTaskError(w, r, err)
	}
}

// answeredAIError answers the errors that are about AI and tells whether err
// was one.
func answeredAIError(w http.ResponseWriter, r *http.Request, err error) bool {
	if code := aiCode(err); code != "" {
		response.RecordFailure(w, err)
		response.Error(w, r, http.StatusForbidden, code, err.Error())
		return true
	}
	return apierror.Write(w, r, err)
}

// SuggestEstimate serves POST /v1/work/projects/{uuid}/estimate-suggestion.
func (h *AI) SuggestEstimate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.EstimateInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.SuggestEstimate(r.Context(), org, user, id, in)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, out)
}

// SuggestRequestLabels serves POST /v1/work/requests/{uuid}/label-suggestion.
func (h *AI) SuggestRequestLabels(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	out, err := h.svc.SuggestRequestLabels(r.Context(), requestCaller(r), id)
	if err != nil {
		if !answeredAIError(w, r, err) {
			writeRequestsError(w, r, err)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, out)
}

// SummarizeTask serves POST /v1/work/tasks/{uuid}/summary.
func (h *AI) SummarizeTask(w http.ResponseWriter, r *http.Request) {
	id, in, ok := summaryInput(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.SummarizeTask(r.Context(), org, user, id, in)
	writeSummary(w, r, out, err, writeTaskError)
}

// SummarizeRequest serves POST /v1/work/requests/{uuid}/summary.
func (h *AI) SummarizeRequest(w http.ResponseWriter, r *http.Request) {
	id, in, ok := summaryInput(w, r)
	if !ok {
		return
	}
	out, err := h.svc.SummarizeRequest(r.Context(), requestCaller(r), id, in)
	writeSummary(w, r, out, err, writeRequestsError)
}

// SummarizeChannelThread serves POST
// /v1/tenant/work/channels/{uuid}/messages/{messageUuid}/summary.
func (h *AI) SummarizeChannelThread(w http.ResponseWriter, r *http.Request) {
	message, ok := pathUUID(w, r, "messageUuid")
	if !ok {
		return
	}
	id, in, ok := summaryInput(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.SummarizeChannelThread(r.Context(), org, user, id, message, in)
	writeSummary(w, r, out, err, writeChannelError)
}

func summaryInput(w http.ResponseWriter, r *http.Request) (id uuid.UUID, in model.SummaryInput, ok bool) {
	if id, ok = pathUUID(w, r, "uuid"); ok {
		ok = decode(w, r, &in)
	}
	return id, in, ok
}

// writeSummary answers with the summary; other answers errors not about AI.
func writeSummary(w http.ResponseWriter, r *http.Request, out model.Summary, err error, other func(http.ResponseWriter, *http.Request, error)) {
	if err != nil {
		if !answeredAIError(w, r, err) {
			other(w, r, err)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, out)
}
