package handler

import (
	"errors"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"strconv"

	attachmentshandler "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

const (
	portalFormMemory   = 8 << 20
	portalFormOverhead = 1 << 20
)

// Throttle limits what one customer sends in 15 minutes (TMS-47). It goes
// behind Authenticate.
func (h *Portal) Throttle(action string, limit int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			me, _ := PortalCustomer(r.Context())
			if ok, wait := h.limiter.Allow(r.Context(), action, me.AccountUUID.String(), limit, portalWindow); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
				response.TooManyRequests(w, r, "Too many messages, try again later")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// PortalCategories serves GET /v1/work/portal/{organization}/projects/{uuid}/request-categories.
func (h *Requests) PortalCategories(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	me, _ := PortalCustomer(r.Context())
	items, err := h.portal.Categories(r.Context(), orgctx.Must(r.Context()).ID, me, id)
	portalAnswer(w, r, map[string]any{"items": items}, err)
}

// PortalCreate serves POST /v1/work/portal/{organization}/projects/{uuid}/requests.
func (h *Requests) PortalCreate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org := orgctx.Must(r.Context())
	me, _ := PortalCustomer(r.Context())
	limit, err := h.portal.MayCreate(r.Context(), org.ID, me, id)
	if err != nil {
		writePortalMessageError(w, r, err)
		return
	}
	msg, files, done, ok := portalForm(w, r, limit)
	if !ok {
		return
	}
	defer done()
	in := model.PortalRequestInput{Subject: r.FormValue("subject"), PortalMessageInput: msg}
	if raw := r.FormValue("category_uuid"); raw != "" {
		category, err := uuid.Parse(raw)
		if err != nil {
			response.ValidationError(w, r, []response.Detail{{Field: "category_uuid", Message: "category_uuid must be a uuid", Code: "invalid"}})
			return
		}
		in.CategoryUUID = &category
	}
	out, change, err := h.portal.Create(r.Context(), org, me, id, in, files)
	if change != nil && out.UUID != uuid.Nil {
		h.activity.Record(r.Context(), nil, model.RequestResource+"."+change.Action, model.RequestResource, &out.UUID, change.Payload, r)
	}
	if err != nil {
		writePortalMessageError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusCreated, out)
}

// PortalReply serves POST /v1/work/portal/{organization}/requests/{uuid}/messages.
func (h *Requests) PortalReply(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org := orgctx.Must(r.Context())
	me, _ := PortalCustomer(r.Context())
	limit, err := h.portal.MayReply(r.Context(), org.ID, me, id)
	if err != nil {
		writePortalMessageError(w, r, err)
		return
	}
	msg, files, done, ok := portalForm(w, r, limit)
	if !ok {
		return
	}
	defer done()
	out, err := h.portal.Reply(r.Context(), org, me, id, msg, files)
	if err != nil {
		writePortalMessageError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusCreated, out)
}

// PortalFileURL serves POST /v1/work/portal/{organization}/requests/{uuid}/attachments/{attachment_uuid}/signed-url.
func (h *Requests) PortalFileURL(w http.ResponseWriter, r *http.Request) {
	id, file, ok := pathPair(w, r, "attachment_uuid")
	if !ok {
		return
	}
	var in struct {
		Variant string `json:"variant"`
	}
	if !decodeOptional(w, r, &in) {
		return
	}
	me, _ := PortalCustomer(r.Context())
	out, err := h.portal.FileURL(r.Context(), orgctx.Must(r.Context()).ID, me, id, file, in.Variant)
	if err != nil {
		writePortalMessageError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, out)
}

// portalForm reads a message with its files, at most limit bytes together.
// When ok is false the response has been written; otherwise done frees them.
func portalForm(w http.ResponseWriter, r *http.Request, limit int64) (in model.PortalMessageInput, files []usecase.PortalFile, done func(), ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, limit+portalFormOverhead)
	if err := r.ParseMultipartForm(portalFormMemory); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			response.Error(w, r, http.StatusRequestEntityTooLarge, attachmentshandler.CodeFileTooLarge, "The files exceed the size limit")
		} else {
			response.BadRequest(w, r, response.CodeValidationError, "Invalid multipart form")
		}
		return in, nil, nil, false
	}
	done = func() { _ = r.MultipartForm.RemoveAll() }
	in.Content = r.FormValue("content")
	if raw := r.FormValue("key"); raw != "" {
		key, err := uuid.Parse(raw)
		if err != nil {
			done()
			response.ValidationError(w, r, []response.Detail{{Field: "key", Message: "key must be a uuid", Code: "invalid"}})
			return in, nil, nil, false
		}
		in.Key = key
	}
	for _, f := range r.MultipartForm.File["files"] {
		files = append(files, portalFile(f))
	}
	return in, files, done, true
}

func portalFile(f *multipart.FileHeader) usecase.PortalFile {
	return usecase.PortalFile{Name: f.Filename, ContentType: f.Header.Get("Content-Type"), Open: func() (io.ReadCloser, error) { return f.Open() }}
}

func writePortalMessageError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrPortalPaused):
		response.RecordFailure(w, err)
		response.Conflict(w, r, "PORTAL_PAUSED", err.Error())
	case errors.Is(err, model.ErrProjectRequestNotFound):
		writeRequestsError(w, r, err)
	default:
		writeAttachmentError(w, r, err)
	}
}
