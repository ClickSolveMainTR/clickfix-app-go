package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// BreakGlass serves break-glass access (TMS-13).
type BreakGlass struct {
	svc      *usecase.BreakGlass
	activity *activity.Recorder
}

// NewBreakGlass builds the handler.
func NewBreakGlass(svc *usecase.BreakGlass, rec *activity.Recorder) *BreakGlass {
	return &BreakGlass{svc: svc, activity: rec}
}

// List serves GET /v1/work/break-glass.
func (h *BreakGlass) List(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	if banned := apiquery.ForbiddenParams(values); len(banned) > 0 {
		response.ValidationError(w, r, []response.Detail{{Field: banned[0], Message: "use limit/offset", Code: "forbidden"}})
		return
	}
	q := apiquery.Parse(values)
	_, user := caller(r)
	items, total, err := h.svc.List(r.Context(), orgctx.Must(r.Context()), user, q.Limit, q.Offset)
	if err != nil {
		writeBreakGlassError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// NotImpersonated refuses support staff and somebody signed in as another
// person: the access is for the member who asks. It comes before the step-up.
func NotImpersonated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if orgctx.Must(r.Context()).Support || authctx.MustPrincipal(r.Context()).ImpersonatorUserID != nil {
			writeBreakGlassError(w, r, model.ErrBreakGlassForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Start serves POST /v1/work/break-glass.
func (h *BreakGlass) Start(w http.ResponseWriter, r *http.Request) {
	var in model.BreakGlassInput
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	out, err := h.svc.Start(r.Context(), orgctx.Must(r.Context()), user, in)
	if err != nil {
		writeBreakGlassError(w, r, err)
		return
	}
	h.record(r, user, events.WorkBreakGlassStarted, out.UUID, usecase.StartedBreakGlass(out.ExpiresAt))
	response.JSON(w, r, http.StatusCreated, out)
}

// Revoke serves POST /v1/work/break-glass/{uuid}/revoke.
func (h *BreakGlass) Revoke(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	out, changed, err := h.svc.Revoke(r.Context(), orgctx.Must(r.Context()), user, id)
	if err != nil {
		writeBreakGlassError(w, r, err)
		return
	}
	if changed {
		h.record(r, user, events.WorkBreakGlassRevoked, id, nil)
	}
	response.JSON(w, r, http.StatusOK, out)
}

func (h *BreakGlass) record(r *http.Request, user int64, action string, id uuid.UUID, payload map[string]any) {
	h.activity.Record(r.Context(), &user, action, model.BreakGlassResource, &id, payload, r)
}

func writeBreakGlassError(w http.ResponseWriter, r *http.Request, err error) {
	response.RecordFailure(w, err)
	var ve *usecase.ValidationError
	switch {
	case errors.As(err, &ve):
		response.ValidationError(w, r, []response.Detail{{Field: ve.Field, Message: ve.Message, Code: ve.Code}})
	case errors.Is(err, model.ErrBreakGlassActive):
		response.Conflict(w, r, "WORK_BREAK_GLASS_ACTIVE", err.Error())
	case errors.Is(err, model.ErrBreakGlassForbidden):
		response.Forbidden(w, r, err.Error())
	case errors.Is(err, model.ErrBreakGlassNotFound):
		response.NotFound(w, r, err.Error())
	default:
		response.InternalErr(w, r, err, "")
	}
}
