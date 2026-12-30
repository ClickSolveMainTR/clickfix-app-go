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

// OverdueNotices serves the settings of the overdue task notices (CF-297).
type OverdueNotices struct {
	svc      *usecase.OverdueNotices
	activity *activity.Recorder
}

// NewOverdueNotices builds the handler.
func NewOverdueNotices(svc *usecase.OverdueNotices, rec *activity.Recorder) *OverdueNotices {
	return &OverdueNotices{svc: svc, activity: rec}
}

// GetSettings serves GET /v1/work/overdue-notices/settings.
func (h *OverdueNotices) GetSettings(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Settings(r.Context(), orgctx.Must(r.Context()))
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// PutSettings serves PUT /v1/work/overdue-notices/settings.
func (h *OverdueNotices) PutSettings(w http.ResponseWriter, r *http.Request) {
	var in model.OverdueSettingsInput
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
			"scope": authz.TypeOrganization, "kind": "overdue_notices", "enabled": out.Enabled,
		}, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}
