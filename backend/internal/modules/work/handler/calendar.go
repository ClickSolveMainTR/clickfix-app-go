package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Calendar serves the calendar of work management (TMS-35).
type Calendar struct {
	svc *usecase.Calendar
}

// NewCalendar builds the handler.
func NewCalendar(svc *usecase.Calendar) *Calendar { return &Calendar{svc: svc} }

// List serves GET /v1/work/calendar.
func (h *Calendar) List(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	var project *uuid.UUID
	if raw := query.Get("project_uuid"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.BadRequest(w, r, "", "project_uuid is not a UUID")
			return
		}
		project = &id
	}
	org, user := caller(r)
	out, err := h.svc.List(r.Context(), org, user, query.Get("from"), query.Get("to"), project)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}
