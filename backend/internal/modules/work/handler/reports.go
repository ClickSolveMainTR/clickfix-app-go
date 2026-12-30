package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Reports serves the reports of work management (TMS-78).
type Reports struct{ svc *usecase.Reports }

// NewReports builds the handler.
func NewReports(svc *usecase.Reports) *Reports { return &Reports{svc: svc} }

// Project serves GET /v1/work/projects/{uuid}/report.
func (h *Reports) Project(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Project(r.Context(), org, user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Department serves GET /v1/work/departments/{uuid}/report.
func (h *Reports) Department(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Department(r.Context(), org, user, id)
	if errors.Is(err, model.ErrReportDepartmentNotFound) {
		response.NotFound(w, r, err.Error())
		return
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// ProjectDashboard serves GET /v1/work/projects/{uuid}/dashboard (TMS-79).
func (h *Reports) ProjectDashboard(w http.ResponseWriter, r *http.Request) {
	dashboard(w, r, h.svc.ProjectDashboard)
}

// DepartmentDashboard serves GET /v1/work/departments/{uuid}/dashboard.
func (h *Reports) DepartmentDashboard(w http.ResponseWriter, r *http.Request) {
	dashboard(w, r, h.svc.DepartmentDashboard)
}

// dashboard reads the path and days, 30 when left out, and writes the answer.
func dashboard(w http.ResponseWriter, r *http.Request, read func(ctx context.Context, org, user int64, id uuid.UUID, days int) (model.Dashboard, error)) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		days, _ = strconv.Atoi(v) // not a number is 0, which is refused
	}
	org, user := caller(r)
	out, err := read(r.Context(), org, user, id, days)
	if errors.Is(err, model.ErrReportDepartmentNotFound) {
		response.NotFound(w, r, err.Error())
		return
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}
