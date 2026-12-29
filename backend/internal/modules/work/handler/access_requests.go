package handler

import (
	"errors"
	"net/http"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// AccessRequests serves requests for access to a project (TMS-62).
type AccessRequests struct {
	svc      *usecase.AccessRequests
	activity *activity.Recorder
}

// NewAccessRequests builds the handler.
func NewAccessRequests(svc *usecase.AccessRequests, rec *activity.Recorder) *AccessRequests {
	return &AccessRequests{svc: svc, activity: rec}
}

// List serves GET /v1/work/access-requests.
func (h *AccessRequests) List(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	values := r.URL.Query()
	box, status := values.Get("box"), values.Get("status")
	if !slices.Contains([]string{"", "mine", "to_decide"}, box) {
		response.ValidationError(w, r, []response.Detail{{Field: "box", Message: "mine or to_decide", Code: "invalid"}})
		return
	}
	if !slices.Contains([]string{"", model.RequestPending, model.RequestApproved, model.RequestRejected, model.RequestCancelled}, status) {
		response.ValidationError(w, r, []response.Detail{{Field: "status", Message: "pending, approved, rejected or cancelled", Code: "invalid"}})
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.List(r.Context(), org, user, model.AccessRequestFilter{Limit: q.Limit, Offset: q.Offset, ToDecide: box == "to_decide", Status: status})
	if err != nil {
		writeRequestError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Create serves POST /v1/work/projects/{uuid}/access-requests.
func (h *AccessRequests) Create(w http.ResponseWriter, r *http.Request) {
	var in model.AccessRequestInput
	project, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Create(r.Context(), org, user, project, in)
	if err != nil {
		writeRequestError(w, r, err)
		return
	}
	h.record(r, "created", out)
	response.JSON(w, r, http.StatusCreated, out)
}

// Approve serves POST /v1/work/access-requests/{uuid}/approve.
func (h *AccessRequests) Approve(w http.ResponseWriter, r *http.Request) {
	var in model.AccessApproval
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decodeOptional(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, window, err := h.svc.Approve(r.Context(), org, user, id, in)
	if err != nil {
		writeRequestError(w, r, err)
		return
	}
	h.record(r, out.Status, out)
	h.activity.Record(r.Context(), &user, model.Resource+".member_set", model.Resource, &out.ProjectUUID,
		usecase.WithWindow(map[string]any{"user_uuid": out.User.UUID.String(), "role": *out.GrantedRole}, window), r)
	response.JSON(w, r, http.StatusOK, out)
}

// Reject serves POST /v1/work/access-requests/{uuid}/reject.
func (h *AccessRequests) Reject(w http.ResponseWriter, r *http.Request) {
	var in model.AccessRejection
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Reject(r.Context(), org, user, id, in)
	h.closed(w, r, out, err)
}

// Cancel serves POST /v1/work/access-requests/{uuid}/cancel.
func (h *AccessRequests) Cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Cancel(r.Context(), org, user, id)
	h.closed(w, r, out, err)
}

func (h *AccessRequests) closed(w http.ResponseWriter, r *http.Request, out model.AccessRequest, err error) {
	if err != nil {
		writeRequestError(w, r, err)
		return
	}
	h.record(r, out.Status, out)
	response.JSON(w, r, http.StatusOK, out)
}

func (h *AccessRequests) record(r *http.Request, action string, out model.AccessRequest) {
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.AccessRequestResource+"."+action, model.AccessRequestResource, &out.UUID, usecase.RequestPayload(out), r)
}

func writeRequestError(w http.ResponseWriter, r *http.Request, err error) {
	for _, c := range []struct {
		err   error
		write func(message string)
	}{
		{model.ErrRequestNotFound, func(m string) { response.NotFound(w, r, m) }},
		{model.ErrRequestForbidden, func(m string) { response.Forbidden(w, r, m) }},
		{model.ErrRequestLimit, func(m string) { response.TooManyRequests(w, r, m) }},
		{model.ErrRequestPending, func(m string) { response.Conflict(w, r, "WORK_ACCESS_REQUEST_PENDING", m) }},
		{model.ErrRequestDecided, func(m string) { response.Conflict(w, r, "WORK_ACCESS_REQUEST_DECIDED", m) }},
		{model.ErrAccessHeld, func(m string) { response.Conflict(w, r, "WORK_ACCESS_ALREADY_HELD", m) }},
	} {
		if errors.Is(err, c.err) {
			response.RecordFailure(w, err)
			c.write(err.Error())
			return
		}
	}
	writeError(w, r, err)
}
