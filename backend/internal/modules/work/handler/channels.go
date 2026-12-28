package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Channels serves /v1/tenant/work/channels (TMS-39).
type Channels struct {
	svc      *usecase.Channels
	activity *activity.Recorder
}

// NewChannels builds the Channels handler.
func NewChannels(svc *usecase.Channels, rec *activity.Recorder) *Channels {
	return &Channels{svc: svc, activity: rec}
}

// List serves GET /v1/tenant/work/channels.
func (h *Channels) List(w http.ResponseWriter, r *http.Request) {
	q, ok := channelListQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.List(r.Context(), org, user, q.Limit, q.Offset)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Available serves GET /v1/tenant/work/channels/available.
func (h *Channels) Available(w http.ResponseWriter, r *http.Request) {
	org, user := caller(r)
	items, err := h.svc.ListAvailable(r.Context(), org, user)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// Open serves POST /v1/tenant/work/channels.
func (h *Channels) Open(w http.ResponseWriter, r *http.Request) {
	var in model.OpenChannelInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	ch, created, err := h.svc.Open(r.Context(), org, user, in)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		h.record(r, "created", ch.UUID, map[string]any{
			"scope":      ch.Scope,
			"scope_uuid": ch.ScopeUUID.String(),

			"announcement": ch.Announcement,
		})
	}
	response.JSON(w, r, status, ch)
}

// ListMessages serves GET /v1/tenant/work/channels/{uuid}/messages.
func (h *Channels) ListMessages(w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := channelListQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.ListMessages(r.Context(), org, user, channelID, q.Limit, q.Offset)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// ListReplies serves GET /v1/tenant/work/channels/{uuid}/messages/{messageUuid}/replies.
func (h *Channels) ListReplies(w http.ResponseWriter, r *http.Request) {
	channelID, messageID, ok := pathPair(w, r, "messageUuid")
	if !ok {
		return
	}
	q, ok := channelListQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.ListReplies(r.Context(), org, user, channelID, messageID, q.Limit, q.Offset)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// PostMessage serves POST /v1/tenant/work/channels/{uuid}/messages.
func (h *Channels) PostMessage(w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.PostChannelMessageInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	msg, err := h.svc.PostMessage(r.Context(), org, user, channelID, in)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusCreated, msg)
}

// EditMessage serves PATCH /v1/tenant/work/channels/{uuid}/messages/{messageUuid}.
func (h *Channels) EditMessage(w http.ResponseWriter, r *http.Request) {
	channelID, messageID, ok := pathPair(w, r, "messageUuid")
	if !ok {
		return
	}
	var in model.EditChannelMessageInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	msg, err := h.svc.EditMessage(r.Context(), org, user, channelID, messageID, in)
	if err != nil {
		writeChannelError(w, r, err)
		return
	}
	h.record(r, "message_updated", channelID, map[string]any{
		"message_uuid": msg.UUID.String(),
	})
	response.JSON(w, r, http.StatusOK, msg)
}

// DeleteMessage serves DELETE /v1/tenant/work/channels/{uuid}/messages/{messageUuid}.
func (h *Channels) DeleteMessage(w http.ResponseWriter, r *http.Request) {
	channelID, messageID, ok := pathPair(w, r, "messageUuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.DeleteMessage(r.Context(), org, user, channelID, messageID); err != nil {
		writeChannelError(w, r, err)
		return
	}
	h.record(r, "message_deleted", channelID, map[string]any{
		"message_uuid": messageID.String(),
	})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// MarkRead serves POST /v1/tenant/work/channels/{uuid}/read.
func (h *Channels) MarkRead(w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.MarkRead(r.Context(), org, user, channelID); err != nil {
		writeChannelError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]bool{"read": true})
}

func (h *Channels) record(r *http.Request, action string, id uuid.UUID, payload map[string]any) {
	if h.activity == nil {
		return
	}
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.ChannelResource+"."+action, model.ChannelResource, &id, payload, r)
}

func channelListQuery(w http.ResponseWriter, r *http.Request) (apiquery.Query, bool) {
	values := r.URL.Query()
	if banned := apiquery.ForbiddenParams(values); len(banned) > 0 {
		response.ValidationError(w, r, []response.Detail{{Field: banned[0], Message: "use limit/offset", Code: "forbidden"}})
		return apiquery.Query{}, false
	}
	q := apiquery.Parse(values)
	if len(q.Sort) > 0 {
		response.ValidationError(w, r, []response.Detail{{Field: "sort", Message: "sort is not supported", Code: "forbidden"}})
		return q, false
	}
	return q, true
}

func writeChannelError(w http.ResponseWriter, r *http.Request, err error) {
	response.RecordFailure(w, err)
	var ve *usecase.ValidationError
	switch {
	case errors.As(err, &ve):
		response.ValidationError(w, r, []response.Detail{{Field: ve.Field, Message: ve.Message, Code: ve.Code}})
	case errors.Is(err, model.ErrChannelNotFound), errors.Is(err, model.ErrMessageNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrMessageForbidden), errors.Is(err, model.ErrAnnouncementReadOnly):
		response.Forbidden(w, r, err.Error())
	case errors.Is(err, model.ErrChannelClosed), errors.Is(err, model.ErrMessageConflict):
		response.Conflict(w, r, response.CodeConflict, err.Error())
	default:
		response.InternalErr(w, r, err, "Unexpected server error")
	}
}
