package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/i18n"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ioengine"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Export serves GET /v1/work/projects/export (TMS-80).
func (h *Projects) Export(w http.ResponseWriter, r *http.Request) {
	x, ok := exportOptions(w, r)
	if !ok {
		return
	}
	f, ok := projectFilter(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	file, err := h.svc.Export(r.Context(), org, user, f, x)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeFile(w, x, file)
}

// Export serves GET /v1/work/projects/{uuid}/tasks/export.
func (h *Tasks) Export(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	x, ok := exportOptions(w, r)
	if !ok {
		return
	}
	f, ok := taskFilter(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	file, err := h.svc.Export(r.Context(), org, user, id, f, x)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	writeFile(w, x, file)
}

// Export serves GET /v1/work/projects/{uuid}/requests/export.
func (h *Requests) Export(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	x, ok := exportOptions(w, r)
	if !ok {
		return
	}
	f, ok := requestFilter(w, r)
	if !ok {
		return
	}
	file, err := h.svc.Export(r.Context(), requestCaller(r), id, f, x)
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	writeFile(w, x, file)
}

// ExportProject serves GET /v1/work/projects/{uuid}/dashboard/export.
func (h *Reports) ExportProject(w http.ResponseWriter, r *http.Request) {
	exportDashboard(w, r, h.svc.ExportProject)
}

// ExportDepartment serves GET /v1/work/departments/{uuid}/dashboard/export.
func (h *Reports) ExportDepartment(w http.ResponseWriter, r *http.Request) {
	exportDashboard(w, r, h.svc.ExportDepartment)
}

func exportDashboard(w http.ResponseWriter, r *http.Request, export func(ctx context.Context, org, user int64, id uuid.UUID, section string, days int, x usecase.ExportOptions) (usecase.File, error)) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	x, ok := exportOptions(w, r)
	if !ok {
		return
	}
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		days, _ = strconv.Atoi(v) // not a number is 0, which is refused
	}
	org, user := caller(r)
	file, err := export(r.Context(), org, user, id, r.URL.Query().Get("section"), days, x)
	if errors.Is(err, model.ErrReportDepartmentNotFound) {
		response.NotFound(w, r, err.Error())
		return
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeFile(w, x, file)
}

// exportOptions reads format and locale; on a bad format it answers and
// returns false.
func exportOptions(w http.ResponseWriter, r *http.Request) (usecase.ExportOptions, bool) {
	x := usecase.ExportOptions{
		Format: ioengine.ExportFormat(r.URL.Query().Get("format")),
		Locale: i18n.Normalize(r.URL.Query().Get("locale")),
	}
	if x.Format != ioengine.ExportCSV && x.Format != ioengine.ExportXLSX {
		response.ValidationError(w, r, []response.Detail{{Field: "format", Message: "format must be csv or xlsx", Code: "invalid"}})
		return x, false
	}
	return x, true
}

func writeFile(w http.ResponseWriter, x usecase.ExportOptions, file usecase.File) {
	kind := ioengine.ContentTypeForExport(x.Format)
	if x.Format == ioengine.ExportCSV {
		kind += "; charset=utf-8"
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", file.Name))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(file.Data)
}
