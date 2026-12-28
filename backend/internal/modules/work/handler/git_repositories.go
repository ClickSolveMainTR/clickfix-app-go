package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/gitdriver"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// maxDelivery bounds a webhook body. A push lists at most 2048 commits.
const maxDelivery = 5 << 20

// Git serves the repository links of a project and their webhook (TMS-54).
type Git struct {
	svc      *usecase.Git
	activity *activity.Recorder
}

// NewGit builds the handler.
func NewGit(svc *usecase.Git, rec *activity.Recorder) *Git {
	return &Git{svc: svc, activity: rec}
}

// List serves GET /v1/work/projects/{uuid}/repositories.
func (h *Git) List(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	items, err := h.svc.List(r.Context(), org, user, id)
	if err != nil {
		writeGitError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// Link serves POST /v1/work/projects/{uuid}/repositories.
func (h *Git) Link(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.GitRepositoryInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	linked, err := h.svc.Link(r.Context(), org, user, id, in)
	if err != nil {
		writeGitError(w, r, err)
		return
	}
	if h.activity != nil {
		h.activity.Record(r.Context(), &user, model.Resource+".repository_linked", model.Resource, &id, map[string]any{"repository": linked.Repository}, r)
	}
	response.JSON(w, r, http.StatusCreated, linked)
}

// Unlink serves DELETE /v1/work/projects/{uuid}/repositories/{repoUuid}.
func (h *Git) Unlink(w http.ResponseWriter, r *http.Request) {
	id, link, ok := pathPair(w, r, "repoUuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.Unlink(r.Context(), org, user, id, link); err != nil {
		writeGitError(w, r, err)
		return
	}
	if h.activity != nil {
		h.activity.Record(r.Context(), &user, model.Resource+".repository_unlinked", model.Resource, &id, map[string]any{"repository_uuid": link.String()}, r)
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"deleted": true})
}

// Webhook serves POST /v1/webhooks/work/git/{uuid}. It has no session: the
// signature is what lets the caller in.
func (h *Git) Webhook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDelivery))
	if err != nil {
		response.BadRequest(w, r, response.CodeValidationError, "Payload too large")
		return
	}
	if err := h.svc.Receive(r.Context(), id, r.Header, body); err != nil {
		writeGitError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"accepted": true})
}

func writeGitError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, gitdriver.ErrSignature):
		response.RecordFailure(w, err)
		response.Unauthorized(w, r, "Invalid webhook signature")
	case errors.Is(err, gitdriver.ErrPayload):
		response.RecordFailure(w, err)
		response.BadRequest(w, r, response.CodeValidationError, "Unreadable delivery; the content type must be application/json")
	case errors.Is(err, entitlement.ErrDenied), errors.Is(err, model.ErrGitRepositoryNotFound):
		response.RecordFailure(w, err)
		response.NotFound(w, r, "")
	case errors.Is(err, model.ErrGitRepositoryTaken):
		response.RecordFailure(w, err)
		taken(w, r, "repository", err)
	case errors.Is(err, model.ErrGitUnavailable):
		response.RecordFailure(w, err)
		response.ServiceUnavailable(w, r, "WORK_GIT_UNAVAILABLE", err.Error())
	default:
		writeError(w, r, err)
	}
}
