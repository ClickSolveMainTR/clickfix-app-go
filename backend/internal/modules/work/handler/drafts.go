package handler

import (
	"crypto/subtle"
	"errors"
	"io"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// collabKeyHeader carries the secret of the collab service.
const collabKeyHeader = "X-Collab-Key"

// maxDraftPeople bounds one question of the collab service.
const maxDraftPeople = 200

// Drafts serves live editing of descriptions (TMS-37) and wiki pages (TMS-38).
type Drafts struct {
	svc    *usecase.Drafts
	secret string
}

// NewDrafts builds the handler.
func NewDrafts(svc *usecase.Drafts, secret string) *Drafts { return &Drafts{svc: svc, secret: secret} }

// Open serves POST /v1/work/tasks/{uuid}/draft-session.
func (h *Drafts) Open(w http.ResponseWriter, r *http.Request) {
	task, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	p := authctx.MustPrincipal(r.Context())
	out, err := h.svc.Open(r.Context(), orgctx.Must(r.Context()), p.UserInternal, p.UserID, task)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// OpenPage serves POST /v1/work/pages/{uuid}/draft-session.
func (h *Drafts) OpenPage(w http.ResponseWriter, r *http.Request) {
	page, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	p := authctx.MustPrincipal(r.Context())
	out, err := h.svc.OpenPage(r.Context(), orgctx.Must(r.Context()), p.UserInternal, p.UserID, page)
	answerPage(w, r, http.StatusOK, out, err)
}

// Service lets only the collab service through.
func (h *Drafts) Service(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get(collabKeyHeader)
		if h.secret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(h.secret)) != 1 {
			response.Unauthorized(w, r, "Invalid service credentials")
			return
		}
		next(w, r)
	}
}

// Authorize serves POST /v1/internal/work/drafts/authorize.
func (h *Drafts) Authorize(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Document string `json:"document"`
		Token    string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.Authorize(r.Context(), in.Document, in.Token)
	if err != nil {
		writeDraftError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// StillAllowed serves POST /v1/internal/work/drafts/still-allowed.
func (h *Drafts) StillAllowed(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Document string      `json:"document"`
		People   []uuid.UUID `json:"people"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.People) > maxDraftPeople {
		response.BadRequest(w, r, response.CodeValidationError, "Too many people")
		return
	}
	out, err := h.svc.StillAllowed(r.Context(), in.Document, in.People)
	if err != nil {
		writeDraftError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string][]uuid.UUID{"people": out})
}

// Load serves GET /v1/internal/work/drafts/state?document=.
func (h *Drafts) Load(w http.ResponseWriter, r *http.Request) {
	state, err := h.svc.Load(r.Context(), r.URL.Query().Get("document"))
	if err != nil {
		writeDraftError(w, r, err)
		return
	}
	if len(state) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(state) // #nosec G705 -- binary state for the collab service, never a page
}

// Store serves PUT /v1/internal/work/drafts/state?document=.
func (h *Drafts) Store(w http.ResponseWriter, r *http.Request) {
	state, err := io.ReadAll(http.MaxBytesReader(w, r.Body, model.MaxDraftBytes+1))
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		err = model.ErrDraftTooLarge
	} else if err != nil || len(state) == 0 {
		response.BadRequest(w, r, response.CodeValidationError, "Invalid request body")
		return
	}
	if err == nil {
		err = h.svc.Store(r.Context(), r.URL.Query().Get("document"), state)
	}
	if err != nil {
		writeDraftError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeDraftError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrDraftDenied):
		response.Forbidden(w, r, err.Error())
	case errors.Is(err, model.ErrDraftTooLarge):
		response.Error(w, r, http.StatusRequestEntityTooLarge, "WORK_DRAFT_TOO_LARGE", err.Error())
	default:
		writeTaskError(w, r, err)
	}
}
