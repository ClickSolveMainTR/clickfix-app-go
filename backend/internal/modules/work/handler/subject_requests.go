package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/compliance/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// SubjectRequests serves the data subject requests of employees (TMS-84).
type SubjectRequests struct {
	svc      *usecase.Service
	activity *activity.Recorder
}

// NewSubjectRequests builds the handler.
func NewSubjectRequests(svc *usecase.Service, rec *activity.Recorder) *SubjectRequests {
	return &SubjectRequests{svc: svc, activity: rec}
}

// Subjects serves GET /v1/work/privacy/subjects.
func (h *SubjectRequests) Subjects(w http.ResponseWriter, r *http.Request) {
	org, _ := caller(r)
	items, err := h.svc.EmployeeSubjects(r.Context(), org, r.URL.Query().Get("q"))
	if err != nil {
		writeSubjectError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// List serves GET /v1/work/privacy/requests.
func (h *SubjectRequests) List(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, _ := caller(r)
	items, total, err := h.svc.EmployeeRequests(r.Context(), org, q.Limit, q.Offset)
	if err != nil {
		writeSubjectError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Create serves POST /v1/work/privacy/requests.
func (h *SubjectRequests) Create(w http.ResponseWriter, r *http.Request) {
	var in usecase.EmployeeRequestInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.CreateEmployeeRequest(r.Context(), org, user, in)
	if err != nil {
		writeSubjectError(w, r, err)
		return
	}
	h.record(r, user, "created", out.UUID, out.Kind)
	response.JSON(w, r, http.StatusCreated, out)
}

// Download serves GET /v1/work/privacy/requests/{uuid}/download.
func (h *SubjectRequests) Download(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	body, err := h.svc.OpenEmployeeExport(r.Context(), org, user, id)
	if err != nil {
		writeSubjectError(w, r, err)
		return
	}
	defer func() { _ = body.Close() }()
	h.record(r, user, "downloaded", id, "export")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="data-subject.zip"`)
	_, _ = io.Copy(w, body)
}

func (h *SubjectRequests) record(r *http.Request, user int64, action string, id uuid.UUID, kind string) {
	h.activity.Record(r.Context(), &user, usecase.EmployeeRequestResource+"."+action, usecase.EmployeeRequestResource, &id, map[string]any{"kind": kind}, r)
}

func writeSubjectError(w http.ResponseWriter, r *http.Request, err error) {
	response.RecordFailure(w, err)
	switch {
	case errors.Is(err, usecase.ErrInvalid):
		response.BadRequest(w, r, response.CodeValidationError, "kind must be export or erase and received_on a day that is not in the future")
	case errors.Is(err, usecase.ErrSubjectNotFound), errors.Is(err, pgx.ErrNoRows):
		response.NotFound(w, r, "")
	case errors.Is(err, usecase.ErrSubjectIsMember):
		response.Conflict(w, r, "SUBJECT_IS_MEMBER", err.Error())
	default:
		response.InternalErr(w, r, err, "")
	}
}
