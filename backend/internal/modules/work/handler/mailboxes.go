package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// Mailboxes serves the e-mail inboxes of projects and departments (TMS-48).
type Mailboxes struct {
	svc      *usecase.Mailboxes
	activity *activity.Recorder
}

// NewMailboxes builds the handler.
func NewMailboxes(svc *usecase.Mailboxes, rec *activity.Recorder) *Mailboxes {
	return &Mailboxes{svc: svc, activity: rec}
}

// List serves GET /v1/work/projects/{uuid}/mailboxes.
func (h *Mailboxes) List(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	items, err := h.svc.List(r.Context(), org, user, id)
	if err != nil {
		writeMailboxError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// Get serves GET /v1/work/mailboxes/{uuid}.
func (h *Mailboxes) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Get(r.Context(), org, user, id)
	if err != nil {
		writeMailboxError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Put serves PUT /v1/work/mailboxes/{uuid}.
func (h *Mailboxes) Put(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.MailboxInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, change, err := h.svc.Set(r.Context(), org, user, id, in)
	if change != nil {
		h.activity.Record(r.Context(), &user, model.MailboxResource+"."+change.Action, model.MailboxResource, &id, change.Payload, r)
	}
	if err != nil {
		writeMailboxError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

func writeMailboxError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrMailboxNotFound):
		response.RecordFailure(w, err)
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrMailboxLinked):
		response.RecordFailure(w, err)
		response.Conflict(w, r, "WORK_MAILBOX_LINKED", err.Error())
	case errors.Is(err, model.ErrMailboxChanged):
		response.RecordFailure(w, err)
		response.Conflict(w, r, "WORK_MAILBOX_CHANGED", err.Error())
	default:
		writeError(w, r, err)
	}
}
