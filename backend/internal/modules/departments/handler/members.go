package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Tree serves GET /v1/tenant/departments/tree.
func (h *Handler) Tree(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Tree(r.Context(), orgctx.Must(r.Context()).ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Members serves GET /v1/tenant/departments/{uuid}/members.
func (h *Handler) Members(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	values := r.URL.Query()
	if banned := apiquery.ForbiddenParams(values); len(banned) > 0 {
		response.ValidationError(w, r, []response.Detail{{Field: banned[0], Message: "use limit/offset", Code: "forbidden"}})
		return
	}
	q := apiquery.Parse(values)
	items, total, err := h.svc.Members(r.Context(), orgctx.Must(r.Context()).ID, id, q.Limit, q.Offset)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// PutMember serves PUT /v1/tenant/departments/{uuid}/members/{userUuid}.
func (h *Handler) PutMember(w http.ResponseWriter, r *http.Request) {
	id, user, ok := memberPath(w, r)
	if !ok {
		return
	}
	added, err := h.svc.AddMember(r.Context(), orgctx.Must(r.Context()).ID, id, user)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if added {
		h.record(r, "departments.member_added", id, map[string]any{"user_uuid": user.String()})
	}
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "member"})
}

// DeleteMember serves DELETE /v1/tenant/departments/{uuid}/members/{userUuid}.
func (h *Handler) DeleteMember(w http.ResponseWriter, r *http.Request) {
	id, user, ok := memberPath(w, r)
	if !ok {
		return
	}
	if err := h.svc.RemoveMember(r.Context(), orgctx.Must(r.Context()).ID, id, user); err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "departments.member_removed", id, map[string]any{"user_uuid": user.String()})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// Memberships serves GET /v1/tenant/members/{userUuid}/memberships.
func (h *Handler) Memberships(w http.ResponseWriter, r *http.Request) {
	user, ok := pathUUID(w, r, "userUuid")
	if !ok {
		return
	}
	out, err := h.svc.Memberships(r.Context(), orgctx.Must(r.Context()).ID, user)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

func memberPath(w http.ResponseWriter, r *http.Request) (department, user uuid.UUID, ok bool) {
	if department, ok = pathUUID(w, r, "uuid"); !ok {
		return department, user, false
	}
	user, ok = pathUUID(w, r, "userUuid")
	return department, user, ok
}
