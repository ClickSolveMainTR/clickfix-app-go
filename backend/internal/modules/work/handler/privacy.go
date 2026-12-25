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

// Privacy serves the privacy notices and the personal data inventory (TMS-82).
type Privacy struct {
	svc      *usecase.Privacy
	activity *activity.Recorder
}

// NewPrivacy builds the handler.
func NewPrivacy(svc *usecase.Privacy, rec *activity.Recorder) *Privacy {
	return &Privacy{svc: svc, activity: rec}
}

// Inventory serves GET /v1/work/privacy/inventory.
func (h *Privacy) Inventory(w http.ResponseWriter, r *http.Request) {
	response.JSON(w, r, http.StatusOK, usecase.PrivacyInventory())
}

// List serves GET /v1/work/privacy/notices.
func (h *Privacy) List(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, _ := caller(r)
	items, total, err := h.svc.List(r.Context(), org, r.URL.Query().Get("audience"), q.Limit, q.Offset)
	if err != nil {
		writePrivacyError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Publish serves POST /v1/work/privacy/notices.
func (h *Privacy) Publish(w http.ResponseWriter, r *http.Request) {
	var in model.PrivacyNoticeInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	n, err := h.svc.Publish(r.Context(), org, user, in)
	if err != nil {
		writePrivacyError(w, r, err)
		return
	}
	h.record(r, &user, "published", n)
	response.JSON(w, r, http.StatusCreated, n)
}

// Reads serves GET /v1/work/privacy/notices/{uuid}/reads.
func (h *Privacy) Reads(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status != "read" && status != "unread" {
		response.ValidationError(w, r, []response.Detail{{Field: "status", Message: "status must be read or unread", Code: "invalid"}})
		return
	}
	items, total, err := h.svc.People(r.Context(), orgctx.Must(r.Context()), id, status == "read", q.Limit, q.Offset)
	if err != nil {
		writePrivacyError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Current serves GET /v1/work/privacy/notice.
func (h *Privacy) Current(w http.ResponseWriter, r *http.Request) {
	_, user := caller(r)
	h.current(w, r, usecase.EmployeeReader(user))
}

// Read serves POST /v1/work/privacy/notices/{uuid}/read.
func (h *Privacy) Read(w http.ResponseWriter, r *http.Request) {
	_, user := caller(r)
	h.read(w, r, usecase.EmployeeReader(user), &user)
}

// PortalCurrent serves GET /v1/work/portal/{organization}/privacy-notice.
func (h *Privacy) PortalCurrent(w http.ResponseWriter, r *http.Request) {
	me, _ := PortalCustomer(r.Context())
	h.current(w, r, usecase.CustomerReader(me))
}

// PortalRead serves POST /v1/work/portal/{organization}/privacy-notices/{uuid}/read.
func (h *Privacy) PortalRead(w http.ResponseWriter, r *http.Request) {
	me, _ := PortalCustomer(r.Context())
	h.read(w, r, usecase.CustomerReader(me), nil)
}

func (h *Privacy) current(w http.ResponseWriter, r *http.Request, reader usecase.PrivacyReader) {
	out, err := h.svc.Current(r.Context(), orgctx.Must(r.Context()), reader)
	if err != nil {
		writePrivacyError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, out)
}

func (h *Privacy) read(w http.ResponseWriter, r *http.Request, reader usecase.PrivacyReader, user *int64) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	out, first, err := h.svc.Read(r.Context(), orgctx.Must(r.Context()), reader, id)
	if err != nil {
		writePrivacyError(w, r, err)
		return
	}
	if first {
		h.record(r, user, "read", *out.Notice)
	}
	response.JSON(w, r, http.StatusOK, out)
}

func (h *Privacy) record(r *http.Request, user *int64, action string, n model.PrivacyNotice) {
	h.activity.Record(r.Context(), user, model.PrivacyResource+"."+action, model.PrivacyResource, &n.UUID,
		map[string]any{"audience": n.Audience, "version": n.Version}, r)
}

func writePrivacyError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrPrivacyNoticeNotFound):
		response.RecordFailure(w, err)
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrPrivacyNoticeSuperseded):
		response.RecordFailure(w, err)
		response.Conflict(w, r, "PRIVACY_NOTICE_SUPERSEDED", err.Error())
	case errors.Is(err, model.ErrPrivacyOnBehalf):
		response.RecordFailure(w, err)
		response.Error(w, r, http.StatusForbidden, "PRIVACY_NOTICE_ON_BEHALF", err.Error())
	default:
		writeError(w, r, err)
	}
}
