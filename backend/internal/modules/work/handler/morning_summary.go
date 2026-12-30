package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// MorningSummaries serves the morning summary (CF-296).
type MorningSummaries struct {
	svc      *usecase.MorningSummaries
	activity *activity.Recorder
}

// NewMorningSummaries builds the handler.
func NewMorningSummaries(svc *usecase.MorningSummaries, rec *activity.Recorder) *MorningSummaries {
	return &MorningSummaries{svc: svc, activity: rec}
}

// GetSettings serves GET /v1/work/morning-summary/settings.
func (h *MorningSummaries) GetSettings(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Settings(r.Context(), orgctx.Must(r.Context()))
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// PutSettings serves PUT /v1/work/morning-summary/settings.
func (h *MorningSummaries) PutSettings(w http.ResponseWriter, r *http.Request) {
	var in model.MorningSummarySettingsInput
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	org := orgctx.Must(r.Context())
	out, changed, err := h.svc.SaveSettings(r.Context(), org, user, in)
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	if changed && h.activity != nil {
		h.activity.Record(r.Context(), &user, model.ConfigResource+".updated", model.ConfigResource, &org.UUID, map[string]any{
			"scope": authz.TypeOrganization, "kind": "morning_summary", "enabled": out.Enabled, "start_hour": out.StartHour, "end_hour": out.EndHour,
		}, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Latest serves GET /v1/work/morning-summary: the latest summary as the
// caller may see it now.
func (h *MorningSummaries) Latest(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Latest(r.Context(), requestCaller(r))
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}
