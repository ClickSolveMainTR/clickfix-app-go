package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// ListComments serves GET /v1/work/tasks/{uuid}/comments.
func (h *Tasks) ListComments(w http.ResponseWriter, r *http.Request) {
	task, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.Comments(r.Context(), org, user, task, q.Limit, q.Offset)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// CreateComment serves POST /v1/work/tasks/{uuid}/comments.
func (h *Tasks) CreateComment(w http.ResponseWriter, r *http.Request) {
	task, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.CommentInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	c, code, err := h.svc.AddComment(r.Context(), org, user, task, in)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	h.recordComment(r, "comment_added", task, c.UUID, code)
	response.JSON(w, r, http.StatusCreated, c)
}

// PatchComment serves PATCH /v1/work/tasks/{uuid}/comments/{comment_uuid}.
func (h *Tasks) PatchComment(w http.ResponseWriter, r *http.Request) {
	task, id, ok := pathPair(w, r, "comment_uuid")
	if !ok {
		return
	}
	var in model.CommentInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	c, code, err := h.svc.EditComment(r.Context(), org, user, task, id, in)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	if code != "" {
		h.recordComment(r, "comment_edited", task, id, code)
	}
	response.JSON(w, r, http.StatusOK, c)
}

// DeleteComment serves DELETE /v1/work/tasks/{uuid}/comments/{comment_uuid}.
func (h *Tasks) DeleteComment(w http.ResponseWriter, r *http.Request) {
	task, id, ok := pathPair(w, r, "comment_uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	code, err := h.svc.DeleteComment(r.Context(), org, user, task, id)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	h.recordComment(r, "comment_deleted", task, id, code)
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// ListCommentEdits serves GET /v1/work/tasks/{uuid}/comments/{comment_uuid}/edits.
func (h *Tasks) ListCommentEdits(w http.ResponseWriter, r *http.Request) {
	task, id, ok := pathPair(w, r, "comment_uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	items, err := h.svc.CommentEdits(r.Context(), org, user, task, id)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (h *Tasks) recordComment(r *http.Request, action string, task, comment uuid.UUID, code string) {
	h.record(r, action, task, map[string]any{"code": code, "comment_uuid": comment})
}
