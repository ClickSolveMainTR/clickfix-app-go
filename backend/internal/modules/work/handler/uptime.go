package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// maxHeartbeat bounds a webhook body of Uptime Kuma.
const maxHeartbeat = 256 << 10

// Uptime serves the Uptime Kuma webhook of a project (TMS-58).
type Uptime struct {
	svc      *usecase.Uptime
	activity *activity.Recorder
}

// NewUptime builds the handler.
func NewUptime(svc *usecase.Uptime, rec *activity.Recorder) *Uptime {
	return &Uptime{svc: svc, activity: rec}
}

// Get serves GET /v1/work/projects/{uuid}/uptime-webhook.
func (h *Uptime) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	hook, err := h.svc.Webhook(r.Context(), org, user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"webhook": hook})
}

// Create serves POST /v1/work/projects/{uuid}/uptime-webhook.
func (h *Uptime) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	hook, err := h.svc.CreateWebhook(r.Context(), org, user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if h.activity != nil {
		h.activity.Record(r.Context(), &user, model.Resource+".uptime_webhook_created", model.Resource, &id, nil, r)
	}
	response.JSON(w, r, http.StatusCreated, hook)
}

// Delete serves DELETE /v1/work/projects/{uuid}/uptime-webhook.
func (h *Uptime) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.DeleteWebhook(r.Context(), org, user, id); err != nil {
		writeError(w, r, err)
		return
	}
	if h.activity != nil {
		h.activity.Record(r.Context(), &user, model.Resource+".uptime_webhook_deleted", model.Resource, &id, nil, r)
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"deleted": true})
}

// Events serves GET /v1/work/projects/{uuid}/monitor-events.
func (h *Uptime) Events(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	items, err := h.svc.Events(r.Context(), org, user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// Receive serves POST /v1/webhooks/work/uptime/{uuid}. It has no session: the
// secret is what lets the caller in.
func (h *Uptime) Receive(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHeartbeat))
	if err != nil {
		response.BadRequest(w, r, response.CodeValidationError, "Payload too large")
		return
	}
	err = h.svc.Receive(r.Context(), id, r.Header.Get(model.UptimeSecretHeader), body)
	switch {
	case errors.Is(err, model.ErrUptimeSignature):
		response.RecordFailure(w, err)
		response.Unauthorized(w, r, "Invalid webhook secret")
	case errors.Is(err, entitlement.ErrDenied):
		response.RecordFailure(w, err)
		response.NotFound(w, r, "")
	case err != nil:
		writeError(w, r, err)
	default:
		response.JSON(w, r, http.StatusOK, map[string]any{"accepted": true})
	}
}
