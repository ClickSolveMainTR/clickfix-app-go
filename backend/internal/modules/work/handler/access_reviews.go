package handler

import (
	"errors"
	"net/http"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// AccessReviews serves the quarterly access reviews (TMS-88).
type AccessReviews struct {
	svc      *usecase.AccessReviews
	activity *activity.Recorder
}

// NewAccessReviews builds the handler.
func NewAccessReviews(svc *usecase.AccessReviews, rec *activity.Recorder) *AccessReviews {
	return &AccessReviews{svc: svc, activity: rec}
}

// Settings serves GET /v1/work/access-reviews/settings.
func (h *AccessReviews) Settings(w http.ResponseWriter, r *http.Request) {
	org, _ := caller(r)
	out, err := h.svc.Settings(r.Context(), org)
	if err != nil {
		writeReviewError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// SaveSettings serves PUT /v1/work/access-reviews/settings.
func (h *AccessReviews) SaveSettings(w http.ResponseWriter, r *http.Request) {
	var in model.AccessReviewSettingsInput
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	scope := orgctx.Must(r.Context())
	out, changed, err := h.svc.SaveSettings(r.Context(), scope, user, in)
	if err != nil {
		writeReviewError(w, r, err)
		return
	}
	if changed {
		h.record(r, usecase.UpdatedReviewSettings(user, scope.UUID, out.Enabled))
	}
	response.JSON(w, r, http.StatusOK, out)
}

// List serves GET /v1/work/access-reviews.
func (h *AccessReviews) List(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if !slices.Contains([]string{"", model.ReviewOpen, model.ReviewCompleted, model.ReviewMissed}, status) {
		response.ValidationError(w, r, []response.Detail{{Field: "status", Message: "open, completed or missed", Code: "invalid"}})
		return
	}
	_, user := caller(r)
	items, total, err := h.svc.List(r.Context(), orgctx.Must(r.Context()), user, model.AccessReviewFilter{Limit: q.Limit, Offset: q.Offset, Status: status})
	if err != nil {
		writeReviewError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Get serves GET /v1/work/access-reviews/{uuid}.
func (h *AccessReviews) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	out, err := h.svc.Get(r.Context(), orgctx.Must(r.Context()), user, id)
	if err != nil {
		writeReviewError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// People serves GET /v1/work/access-reviews/{uuid}/people.
func (h *AccessReviews) People(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	_, user := caller(r)
	items, total, err := h.svc.People(r.Context(), orgctx.Must(r.Context()), user, id, q.Limit, q.Offset)
	if err != nil {
		writeReviewError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Access serves GET /v1/work/access-reviews/{uuid}/people/{userUuid}/access.
func (h *AccessReviews) Access(w http.ResponseWriter, r *http.Request) {
	id, member, ok := reviewPath(w, r)
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	_, user := caller(r)
	out, err := h.svc.Access(r.Context(), orgctx.Must(r.Context()), user, id, member, model.AccessFilter{
		Limit: q.Limit, Offset: q.Offset, Q: q.Q, Archived: r.URL.Query().Get("archived") == "true",
	})
	if err != nil {
		writeReviewError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, accessPage{Page: apiquery.NewPage(out.Items, out.Total, q.Limit, q.Offset), HasModuleAccess: out.HasModuleAccess})
}

// Grants serves GET /v1/work/access-reviews/{uuid}/people/{userUuid}/grants.
func (h *AccessReviews) Grants(w http.ResponseWriter, r *http.Request) {
	id, member, ok := reviewPath(w, r)
	if !ok {
		return
	}
	_, user := caller(r)
	items, err := h.svc.Grants(r.Context(), orgctx.Must(r.Context()), user, id, member)
	if err != nil {
		writeReviewError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// Review serves POST /v1/work/access-reviews/{uuid}/people/{userUuid}/review.
func (h *AccessReviews) Review(w http.ResponseWriter, r *http.Request) {
	id, member, ok := reviewPath(w, r)
	if !ok {
		return
	}
	_, user := caller(r)
	out, entries, err := h.svc.Review(r.Context(), orgctx.Must(r.Context()), user, id, member)
	if err != nil {
		writeReviewError(w, r, err)
		return
	}
	h.record(r, entries...)
	response.JSON(w, r, http.StatusOK, out)
}

func (h *AccessReviews) record(r *http.Request, entries ...audit.Entry) {
	_, user := caller(r)
	for _, e := range entries {
		h.activity.Record(r.Context(), &user, e.Action, e.Resource, &e.ResourceUUID, e.Payload, r)
	}
}

func reviewPath(w http.ResponseWriter, r *http.Request) (review, member uuid.UUID, ok bool) {
	if review, ok = pathUUID(w, r, "uuid"); ok {
		member, ok = pathUUID(w, r, "userUuid")
	}
	return review, member, ok
}

func writeReviewError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrReviewNotFound), errors.Is(err, model.ErrPersonNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrReviewForbidden):
		response.Error(w, r, http.StatusForbidden, "WORK_ACCESS_REVIEW_FORBIDDEN", err.Error())
	case errors.Is(err, model.ErrReviewClosed):
		response.Conflict(w, r, "WORK_ACCESS_REVIEW_CLOSED", err.Error())
	default:
		writeError(w, r, err)
		return
	}
	response.RecordFailure(w, err)
}
