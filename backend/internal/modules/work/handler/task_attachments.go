package handler

import (
	"errors"
	"net/http"

	attachmentshandler "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/handler"
	attachmentsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// ListAttachments serves GET /v1/work/tasks/{uuid}/attachments.
func (h *Tasks) ListAttachments(w http.ResponseWriter, r *http.Request) {
	task, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.Attachments(r.Context(), org, user, task, q.Limit, q.Offset)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// CreateAttachment serves POST /v1/work/tasks/{uuid}/attachments.
func (h *Tasks) CreateAttachment(w http.ResponseWriter, r *http.Request) {
	task, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	limit, err := h.svc.MayAttach(r.Context(), org, user, task)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	file, header, done, ok := attachmentshandler.FormFile(w, r, limit)
	if !ok {
		return
	}
	defer done()
	a, code, err := h.svc.Attach(r.Context(), orgctx.Must(r.Context()), user, task, header.Filename, header.Header.Get("Content-Type"), file)
	switch {
	case errors.Is(err, attachmentsusecase.ErrInfected):
		h.recordAttachment(r, "attachment_quarantined", task, a.UUID, code)
		writeAttachmentError(w, r, err)
	case err != nil:
		writeAttachmentError(w, r, err)
	default:
		h.recordAttachment(r, "attachment_added", task, a.UUID, code)
		response.JSON(w, r, http.StatusCreated, a)
	}
}

// CreateAttachmentURL serves POST /v1/work/tasks/{uuid}/attachments/{attachment_uuid}/signed-url.
func (h *Tasks) CreateAttachmentURL(w http.ResponseWriter, r *http.Request) {
	task, id, ok := pathPair(w, r, "attachment_uuid")
	if !ok {
		return
	}
	var in struct {
		Variant string `json:"variant"`
	}
	if !decodeOptional(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.AttachmentURL(r.Context(), org, user, task, id, in.Variant)
	if err != nil {
		writeAttachmentError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// DeleteAttachment serves DELETE /v1/work/tasks/{uuid}/attachments/{attachment_uuid}.
func (h *Tasks) DeleteAttachment(w http.ResponseWriter, r *http.Request) {
	task, id, ok := pathPair(w, r, "attachment_uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	code, err := h.svc.DeleteAttachment(r.Context(), org, user, task, id)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	h.recordAttachment(r, "attachment_deleted", task, id, code)
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Tasks) recordAttachment(r *http.Request, action string, task, id uuid.UUID, code string) {
	h.record(r, action, task, map[string]any{"code": code, "attachment_uuid": id})
}

// writeAttachmentError answers like the attachments module when the error is
// one of its own.
func writeAttachmentError(w http.ResponseWriter, r *http.Request, err error) {
	for _, own := range []error{
		attachmentsusecase.ErrNotFound, attachmentsusecase.ErrInvalidRequest, attachmentsusecase.ErrTooLarge, attachmentsusecase.ErrQuotaExceeded,
		attachmentsusecase.ErrUnsupportedType, attachmentsusecase.ErrInfected, attachmentsusecase.ErrScanUnavailable,
	} {
		if errors.Is(err, own) {
			attachmentshandler.WriteError(w, r, err)
			return
		}
	}
	writeTaskError(w, r, err)
}
