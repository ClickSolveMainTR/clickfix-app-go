package handler

import (
	"errors"
	"net/http"
	"slices"

	attachmentshandler "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// ChatReviews serves reviews of work channels (TMS-64).
type ChatReviews struct {
	svc      *usecase.ChatReviews
	activity *activity.Recorder
}

// NewChatReviews builds the handler.
func NewChatReviews(svc *usecase.ChatReviews, rec *activity.Recorder) *ChatReviews {
	return &ChatReviews{svc: svc, activity: rec}
}

// ChatReviewOwnSession refuses support staff and somebody signed in as another
// person: one person could be both the one who asks and the one who approves.
func ChatReviewOwnSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if orgctx.Must(r.Context()).Support || authctx.MustPrincipal(r.Context()).ImpersonatorUserID != nil {
			writeChatReviewError(w, r, model.ErrChatReviewForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Channels serves GET /v1/work/chat-reviews/channels.
func (h *ChatReviews) Channels(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, _ := caller(r)
	items, total, err := h.svc.Channels(r.Context(), org, q.Q, q.Limit, q.Offset)
	if err != nil {
		writeChatReviewError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// List serves GET /v1/work/chat-reviews.
func (h *ChatReviews) List(w http.ResponseWriter, r *http.Request) {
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
	items, total, err := h.svc.List(r.Context(), org, user, model.ChatReviewFilter{Limit: q.Limit, Offset: q.Offset, ToDecide: box == "to_decide", Status: status})
	if err != nil {
		writeChatReviewError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Create serves POST /v1/work/chat-reviews.
func (h *ChatReviews) Create(w http.ResponseWriter, r *http.Request) {
	var in model.ChatReviewInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Create(r.Context(), org, user, in)
	h.changed(w, r, http.StatusCreated, "created", out, err)
}

// Get serves GET /v1/work/chat-reviews/{uuid}.
func (h *ChatReviews) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, _ := caller(r)
	out, err := h.svc.Get(r.Context(), org, id)
	if err != nil {
		writeChatReviewError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Approve serves POST /v1/work/chat-reviews/{uuid}/approve.
func (h *ChatReviews) Approve(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Approve(r.Context(), org, user, id)
	h.changed(w, r, http.StatusOK, out.Status, out, err)
}

// Reject serves POST /v1/work/chat-reviews/{uuid}/reject.
func (h *ChatReviews) Reject(w http.ResponseWriter, r *http.Request) {
	var in model.ChatReviewRejection
	id, ok := pathUUID(w, r, "uuid")
	if !ok || !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Reject(r.Context(), org, user, id, in)
	h.changed(w, r, http.StatusOK, out.Status, out, err)
}

// Cancel serves POST /v1/work/chat-reviews/{uuid}/cancel.
func (h *ChatReviews) Cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Cancel(r.Context(), org, user, id)
	h.changed(w, r, http.StatusOK, out.Status, out, err)
}

// Revoke serves POST /v1/work/chat-reviews/{uuid}/revoke.
func (h *ChatReviews) Revoke(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Revoke(r.Context(), org, user, id)
	h.changed(w, r, http.StatusOK, "revoked", out, err)
}

// Messages serves GET /v1/work/chat-reviews/{uuid}/messages. It is a read that
// is recorded, so no cache may answer it.
func (h *ChatReviews) Messages(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, entry, err := h.svc.Messages(r.Context(), org, user, id, q.Limit, q.Offset)
	if err != nil {
		writeChatReviewError(w, r, err)
		return
	}
	h.record(r, entry)
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// FileURL serves POST .../messages/{messageUuid}/attachments/{attachmentUuid}/signed-url.
func (h *ChatReviews) FileURL(w http.ResponseWriter, r *http.Request) {
	ids := [3]uuid.UUID{}
	for i, name := range []string{"uuid", "messageUuid", "attachmentUuid"} {
		id, ok := pathUUID(w, r, name)
		if !ok {
			return
		}
		ids[i] = id
	}
	org, user := caller(r)
	out, entry, err := h.svc.FileURL(r.Context(), org, user, ids[0], ids[1], ids[2])
	if err != nil {
		writeChatReviewError(w, r, err)
		return
	}
	h.record(r, entry)
	response.JSON(w, r, http.StatusOK, out)
}

func (h *ChatReviews) changed(w http.ResponseWriter, r *http.Request, status int, action string, out model.ChatReview, err error) {
	if err != nil {
		writeChatReviewError(w, r, err)
		return
	}
	_, user := caller(r)
	h.record(r, usecase.ChatReviewAudit(user, action, out.UUID, usecase.ChatReviewPayload(out)))
	response.JSON(w, r, status, out)
}

func (h *ChatReviews) record(r *http.Request, e audit.Entry) {
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, e.Action, e.Resource, &e.ResourceUUID, e.Payload, r)
}

func writeChatReviewError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case attachmentshandler.Owns(err):
		attachmentshandler.WriteError(w, r, err)
		return
	case errors.Is(err, model.ErrChatReviewNotFound), errors.Is(err, model.ErrChannelNotFound), errors.Is(err, model.ErrMessageNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrChatReviewForbidden):
		response.Error(w, r, http.StatusForbidden, "WORK_CHAT_REVIEW_FORBIDDEN", err.Error())
	case errors.Is(err, model.ErrChatReviewPending):
		response.Conflict(w, r, "WORK_CHAT_REVIEW_PENDING", err.Error())
	case errors.Is(err, model.ErrChatReviewDecided):
		response.Conflict(w, r, "WORK_CHAT_REVIEW_DECIDED", err.Error())
	case errors.Is(err, model.ErrChatReviewClosed):
		response.Conflict(w, r, "WORK_CHAT_REVIEW_CLOSED", err.Error())
	case errors.Is(err, model.ErrChatReviewNoApprover):
		response.Conflict(w, r, "WORK_CHAT_REVIEW_NO_APPROVER", err.Error())
	default:
		writeError(w, r, err)
		return
	}
	response.RecordFailure(w, err)
}
