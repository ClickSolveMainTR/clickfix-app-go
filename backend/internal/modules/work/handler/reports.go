package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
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
