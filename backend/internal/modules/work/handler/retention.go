package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// Retention serves the retention periods and the destruction reports (TMS-83).
type Retention struct {
	svc      *usecase.Retention
	activity *activity.Recorder
}

// NewRetention builds the handler.
func NewRetention(svc *usecase.Retention, rec *activity.Recorder) *Retention {
	return &Retention{svc: svc, activity: rec}
}

// Get serves GET /v1/work/retention.
func (h *Retention) Get(w http.ResponseWriter, r *http.Request) {
	org, _ := caller(r)
	out, err := h.svc.Get(r.Context(), org)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Save serves PUT /v1/work/retention.
func (h *Retention) Save(w http.ResponseWriter, r *http.Request) {
	var in model.RetentionPeriods
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	id := orgctx.Must(r.Context()).UUID
	out, changed, err := h.svc.Save(r.Context(), org, user, id, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if len(changed) > 0 {
		e := usecase.UpdatedRetention(user, id, in)
		h.activity.Record(r.Context(), &user, e.Action, e.Resource, &id, e.Payload, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Reports serves GET /v1/work/retention/reports.
func (h *Retention) Reports(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, _ := caller(r)
	items, total, err := h.svc.Reports(r.Context(), org, q.Limit, q.Offset)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}
