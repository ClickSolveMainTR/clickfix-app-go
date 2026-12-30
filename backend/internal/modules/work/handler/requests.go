package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Requests serves the requests of projects in the panel and in the portal
// (TMS-46).
type Requests struct {
	svc      *usecase.Requests
	portal   *usecase.PortalRequests
	activity *activity.Recorder
}

// NewRequests builds the handler.
func NewRequests(svc *usecase.Requests, portal *usecase.PortalRequests, rec *activity.Recorder) *Requests {
	return &Requests{svc: svc, portal: portal, activity: rec}
}

func requestCaller(r *http.Request) usecase.Caller {
	p := authctx.MustPrincipal(r.Context())
	return usecase.Caller{Org: orgctx.Must(r.Context()), User: p.UserInternal, UserUUID: p.UserID}
}

// List serves GET /v1/work/projects/{uuid}/requests.
func (h *Requests) List(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	f, ok := requestFilter(w, r)
	if !ok {
		return
	}
	items, total, err := h.svc.List(r.Context(), requestCaller(r), id, f)
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, f.Limit, f.Offset))
}

// requestFilter reads the filters of the list and the export; on a bad one it
// answers and returns false.
func requestFilter(w http.ResponseWriter, r *http.Request) (f model.RequestFilter, ok bool) {
	q, ok := listQuery(w, r)
	if !ok {
		return f, false
	}
	f = model.RequestFilter{Limit: q.Limit, Offset: q.Offset, Q: q.Q}
	for name, dst := range map[string]*[]uuid.UUID{"status": &f.Statuses, "category": &f.Categories} {
		for _, raw := range apiquery.SplitCSV(r.URL.Query().Get(name)) {
			v, err := uuid.Parse(raw)
			if err != nil || len(*dst) == model.MaxTaskFilterValues {
				response.ValidationError(w, r, []response.Detail{{Field: name, Message: name + " must be a list of uuids", Code: "invalid"}})
				return f, false
			}
			*dst = append(*dst, v)
		}
	}
	return f, true
}

// Create serves POST /v1/work/projects/{uuid}/requests.
func (h *Requests) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.RequestInput
	if !decode(w, r, &in) {
		return
	}
	out, change, err := h.svc.Create(r.Context(), requestCaller(r), id, in)
	h.finish(w, r, http.StatusCreated, out, change, err)
}

// Get serves GET /v1/work/requests/{uuid}.
func (h *Requests) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	out, err := h.svc.Get(r.Context(), requestCaller(r), id)
	h.finish(w, r, http.StatusOK, out, nil, err)
}

// Put serves PUT /v1/work/requests/{uuid}.
func (h *Requests) Put(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.RequestLinkInput
	if !decode(w, r, &in) {
		return
	}
	out, change, err := h.svc.Link(r.Context(), requestCaller(r), id, in)
	h.finish(w, r, http.StatusOK, out, change, err)
}

// Patch serves PATCH /v1/work/requests/{uuid}.
func (h *Requests) Patch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.RequestPatch
	if !decode(w, r, &in) {
		return
	}
	out, change, err := h.svc.Update(r.Context(), requestCaller(r), id, in)
	h.finish(w, r, http.StatusOK, out, change, err)
}

// Delete serves DELETE /v1/work/requests/{uuid}.
func (h *Requests) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	change, err := h.svc.Unlink(r.Context(), requestCaller(r), id)
	h.finish(w, r, http.StatusOK, model.RequestLink{}, change, err)
}

// Waiting serves GET /v1/work/projects/{uuid}/waiting-requests (TMS-50).
func (h *Requests) Waiting(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	items, total, err := h.svc.Waiting(r.Context(), requestCaller(r), id, q.Limit)
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items, "total": total})
}

// Reject serves DELETE /v1/work/requests/{uuid}/waiting.
func (h *Requests) Reject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	change, err := h.svc.Reject(r.Context(), requestCaller(r), id)
	h.finish(w, r, http.StatusOK, model.RequestLink{}, change, err)
}

// finish records the change, if there is one, and answers. A change that was
// saved is recorded even when the answer could not be read afterwards.
func (h *Requests) finish(w http.ResponseWriter, r *http.Request, status int, out model.RequestLink, change *model.RequestChange, err error) {
	if change != nil {
		id := uuid.Nil
		if out.Request != nil {
			id = out.Request.UUID
		} else if v, perr := uuid.Parse(r.PathValue("uuid")); perr == nil {
			id = v
		}
		_, user := caller(r)
		h.activity.Record(r.Context(), &user, model.RequestResource+"."+change.Action, model.RequestResource, &id, change.Payload, r)
	}
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	response.JSON(w, r, status, out)
}

// PortalProjects serves GET /v1/work/portal/{organization}/projects.
func (h *Requests) PortalProjects(w http.ResponseWriter, r *http.Request) {
	me, _ := PortalCustomer(r.Context())
	items, err := h.portal.Projects(r.Context(), orgctx.Must(r.Context()).ID, me)
	portalAnswer(w, r, map[string]any{"items": items}, err)
}

// PortalList serves GET /v1/work/portal/{organization}/projects/{uuid}/requests.
func (h *Requests) PortalList(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	me, _ := PortalCustomer(r.Context())
	items, total, err := h.portal.List(r.Context(), orgctx.Must(r.Context()).ID, me, id, q.Limit, q.Offset)
	portalAnswer(w, r, apiquery.NewPage(items, total, q.Limit, q.Offset), err)
}

// PortalGet serves GET /v1/work/portal/{organization}/requests/{uuid}.
func (h *Requests) PortalGet(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	me, _ := PortalCustomer(r.Context())
	out, err := h.portal.Get(r.Context(), orgctx.Must(r.Context()).ID, me, id)
	portalAnswer(w, r, out, err)
}

// PortalMessages serves GET /v1/work/portal/{organization}/requests/{uuid}/messages.
func (h *Requests) PortalMessages(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	me, _ := PortalCustomer(r.Context())
	out, err := h.portal.Messages(r.Context(), orgctx.Must(r.Context()).ID, me, id, q.Limit, q.Offset)
	portalAnswer(w, r, out, err)
}

func portalAnswer(w http.ResponseWriter, r *http.Request, out any, err error) {
	if err != nil {
		writeRequestsError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, out)
}

func writeRequestsError(w http.ResponseWriter, r *http.Request, err error) {
	conflict := func(code string) {
		response.RecordFailure(w, err)
		response.Conflict(w, r, code, err.Error())
	}
	switch {
	case errors.Is(err, model.ErrProjectRequestNotFound):
		response.RecordFailure(w, err)
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrRequestLinked):
		conflict("WORK_REQUEST_LINKED")
	case errors.Is(err, model.ErrRequestMerged):
		conflict("WORK_REQUEST_MERGED")
	case errors.Is(err, model.ErrRequestChanged):
		conflict("WORK_REQUEST_CHANGED")
	default:
		writeTaskError(w, r, err)
	}
}
