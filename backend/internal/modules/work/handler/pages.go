package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Pages serves notes and wiki pages (TMS-38).
type Pages struct {
	svc *usecase.Pages
}

// NewPages builds the handler.
func NewPages(svc *usecase.Pages) *Pages { return &Pages{svc: svc} }

func writePageError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrPageNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrPageForbidden):
		response.Forbidden(w, r, "You cannot change this wiki")
	case errors.Is(err, model.ErrPageChanged):
		response.Conflict(w, r, "WORK_PAGE_CHANGED", err.Error())
	default:
		writeError(w, r, err)
	}
}

func answerPage[T any](w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		writePageError(w, r, err)
		return
	}
	response.JSON(w, r, status, out)
}

// Departments serves GET /v1/work/page-departments.
func (h *Pages) Departments(w http.ResponseWriter, r *http.Request) {
	org, user := caller(r)
	out, err := h.svc.Departments(r.Context(), org, user)
	answerPage(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

// List serves GET /v1/work/pages.
func (h *Pages) List(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	in := model.PageSpace{Scope: values.Get("scope")}
	if name := in.Scope + "_uuid"; values.Get(name) != "" {
		id, err := uuid.Parse(values.Get(name))
		if err != nil {
			response.BadRequest(w, r, response.CodeValidationError, name+" is not a valid uuid")
			return
		}
		in.UUID = &id
	}
	org, user := caller(r)
	out, err := h.svc.List(r.Context(), org, user, in, values.Get("deleted") == "true")
	answerPage(w, r, http.StatusOK, out, err)
}

// Create serves POST /v1/work/pages.
func (h *Pages) Create(w http.ResponseWriter, r *http.Request) {
	var in model.PageInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Create(r.Context(), org, user, in)
	answerPage(w, r, http.StatusCreated, out, err)
}

// Get serves GET /v1/work/pages/{uuid}.
func (h *Pages) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Get(r.Context(), org, user, id)
	answerPage(w, r, http.StatusOK, out, err)
}

// Patch serves PATCH /v1/work/pages/{uuid}.
func (h *Pages) Patch(w http.ResponseWriter, r *http.Request) {
	var in model.PagePatch
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Update(r.Context(), org, user, id, in)
	answerPage(w, r, http.StatusOK, out, err)
}

// Delete serves DELETE /v1/work/pages/{uuid}.
func (h *Pages) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	n, err := h.svc.Delete(r.Context(), org, user, id)
	answerPage(w, r, http.StatusOK, map[string]int{"deleted": n}, err)
}

// Restore serves POST /v1/work/pages/{uuid}/restore.
func (h *Pages) Restore(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Restore(r.Context(), org, user, id)
	answerPage(w, r, http.StatusOK, out, err)
}

// Versions serves GET /v1/work/pages/{uuid}/versions.
func (h *Pages) Versions(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.Versions(r.Context(), org, user, id, q.Limit, q.Offset)
	answerPage(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset), err)
}

func pathVersion(w http.ResponseWriter, r *http.Request) (uuid.UUID, int64, bool) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return id, 0, false
	}
	version, err := strconv.ParseInt(r.PathValue("version"), 10, 64)
	if err != nil || version < 1 {
		response.BadRequest(w, r, response.CodeValidationError, "version is not a valid number")
		return id, 0, false
	}
	return id, version, true
}

// Version serves GET /v1/work/pages/{uuid}/versions/{version}.
func (h *Pages) Version(w http.ResponseWriter, r *http.Request) {
	id, version, ok := pathVersion(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Version(r.Context(), org, user, id, version)
	answerPage(w, r, http.StatusOK, out, err)
}

// RestoreVersion serves POST /v1/work/pages/{uuid}/versions/{version}/restore.
func (h *Pages) RestoreVersion(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version *int64 `json:"version"`
	}
	id, version, ok := pathVersion(w, r)
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.RestoreVersion(r.Context(), org, user, id, version, in.Version)
	answerPage(w, r, http.StatusOK, out, err)
}
