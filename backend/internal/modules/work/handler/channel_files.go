package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/chatfiles"
	attachmentshandler "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// CreateAttachment serves POST /v1/tenant/work/channels/{uuid}/messages/{messageUuid}/attachments.
func (h *Channels) CreateAttachment(w http.ResponseWriter, r *http.Request) {
	channel, message, ok := pathPair(w, r, "messageUuid")
	if !ok {
		return
	}
	org, user := caller(r)
	limit, err := h.svc.MayAttach(r.Context(), org, user, channel, message)
	if err != nil {
		writeChannelFileError(w, r, err)
		return
	}
	body, header, done, ok := attachmentshandler.FormFile(w, r, limit)
	if !ok {
		return
	}
	defer done()
	file, err := h.svc.Attach(r.Context(), orgctx.Must(r.Context()), user, channel, message, header.Filename, header.Header.Get("Content-Type"), body)
	if err != nil {
		writeChannelFileError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusCreated, file)
}

// CreateAttachmentURL serves POST .../attachments/{attachmentUuid}/signed-url.
func (h *Channels) CreateAttachmentURL(w http.ResponseWriter, r *http.Request) {
	channel, message, ok := pathPair(w, r, "messageUuid")
	if !ok {
		return
	}
	file, ok := pathUUID(w, r, "attachmentUuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.FileURL(r.Context(), org, user, channel, message, file)
	if err != nil {
		writeChannelFileError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

func writeChannelFileError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case attachmentshandler.Owns(err):
		attachmentshandler.WriteError(w, r, err)
	case errors.Is(err, chatfiles.ErrTooMany):
		response.Conflict(w, r, response.CodeConflict, "A message carries at most 10 files")
	default:
		writeChannelError(w, r, err)
	}
}
