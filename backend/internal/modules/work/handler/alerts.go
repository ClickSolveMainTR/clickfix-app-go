package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// Alerts serves the alarms about suspicious access (TMS-86).
type Alerts struct {
	svc      *usecase.Alerts
	activity *activity.Recorder
}

// NewAlerts builds the handler.
func NewAlerts(svc *usecase.Alerts, rec *activity.Recorder) *Alerts {
	return &Alerts{svc: svc, activity: rec}
}

// List serves GET /v1/work/alerts.
func (h *Alerts) List(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	if banned := apiquery.ForbiddenParams(values); len(banned) > 0 {
		response.ValidationError(w, r, []response.Detail{{Field: banned[0], Message: "use limit/offset", Code: "forbidden"}})
		return
	}
	var acknowledged *bool
	switch status := values.Get("status"); status {
	case "":
	case "open", "acknowledged":
		v := status == "acknowledged"
		acknowledged = &v
	default:
		response.ValidationError(w, r, []response.Detail{{Field: "status", Message: "open or acknowledged", Code: "invalid"}})
		return
	}
	q := apiquery.Parse(values)
	org, _ := caller(r)
	items, total, err := h.svc.List(r.Context(), org, acknowledged, q.Limit, q.Offset)
	if err != nil {
		writeAlertError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Acknowledge serves POST /v1/work/alerts/{uuid}/acknowledge.
func (h *Alerts) Acknowledge(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, changed, err := h.svc.Acknowledge(r.Context(), org, user, id)
	if err != nil {
		writeAlertError(w, r, err)
		return
	}
	if changed {
		h.activity.Record(r.Context(), &user, model.AlertResource+".acknowledged", model.AlertResource, &id, map[string]any{"rule": out.Rule}, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Rules serves GET /v1/work/alert-rules.
func (h *Alerts) Rules(w http.ResponseWriter, r *http.Request) {
	org, _ := caller(r)
	items, err := h.svc.Rules(r.Context(), org)
	if err != nil {
		writeAlertError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// SetRule serves PUT /v1/work/alert-rules/{rule}.
func (h *Alerts) SetRule(w http.ResponseWriter, r *http.Request) {
	var in model.AlertRuleInput
	if !decode(w, r, &in) {
		return
	}
	org := orgctx.Must(r.Context())
	_, user := caller(r)
	out, changed, err := h.svc.SetRule(r.Context(), org, user, r.PathValue("rule"), in)
	if err != nil {
		writeAlertError(w, r, err)
		return
	}
	if changed {
		h.activity.Record(r.Context(), &user, model.AlertRuleResource+".updated", model.AlertRuleResource, &org.UUID,
			usecase.AlertRulePayload(out.Rule, out.Enabled, *out.Threshold, *out.WindowMinutes), r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

func writeAlertError(w http.ResponseWriter, r *http.Request, err error) {
	response.RecordFailure(w, err)
	var ve *usecase.ValidationError
	switch {
	case errors.As(err, &ve):
		response.ValidationError(w, r, []response.Detail{{Field: ve.Field, Message: ve.Message, Code: ve.Code}})
	case errors.Is(err, model.ErrAlertNotFound), errors.Is(err, model.ErrAlertRuleNotFound):
		response.NotFound(w, r, err.Error())
	default:
		response.InternalErr(w, r, err, "")
	}
}
