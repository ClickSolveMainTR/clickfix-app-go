package handler

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/clientip"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ratelimit"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

const (
	portalScheme = "Portal "
	portalWindow = 15 * time.Minute
)

// Portal serves the portal accounts in the panel and the customer's own
// sign-in (TMS-44).
type Portal struct {
	svc      *usecase.Portal
	activity *activity.Recorder
	limiter  *ratelimit.Limiter
}

// NewPortal builds the handler.
func NewPortal(svc *usecase.Portal, rec *activity.Recorder, limiter *ratelimit.Limiter) *Portal {
	return &Portal{svc: svc, activity: rec, limiter: limiter}
}

// List serves GET /v1/work/portal-accounts.
func (h *Portal) List(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	f := model.PortalAccountFilter{Limit: q.Limit, Offset: q.Offset, Q: q.Q}
	if raw := r.URL.Query().Get("contact"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.ValidationError(w, r, []response.Detail{{Field: "contact", Message: "contact must be a uuid", Code: "invalid"}})
			return
		}
		f.Contact = &id
	}
	org, _ := caller(r)
	items, total, err := h.svc.List(r.Context(), org, f)
	if err != nil {
		writePortalError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Create serves POST /v1/work/portal-accounts.
func (h *Portal) Create(w http.ResponseWriter, r *http.Request) {
	var in model.PortalAccountInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	a, err := h.svc.Create(r.Context(), org, user, in)
	if err != nil {
		writePortalError(w, r, err)
		return
	}
	h.record(r, &user, "created", a.UUID, map[string]any{"contact_uuid": a.Contact.UUID.String(), "role": a.Role})
	response.JSON(w, r, http.StatusCreated, a)
}

// Patch serves PATCH /v1/work/portal-accounts/{uuid}.
func (h *Portal) Patch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.PortalAccountPatch
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	a, changed, err := h.svc.Update(r.Context(), org, user, id, in)
	if err != nil {
		writePortalError(w, r, err)
		return
	}
	if len(changed) > 0 {
		h.record(r, &user, "updated", id, map[string]any{"changed_fields": changed, "role": a.Role, "status": a.Status})
	}
	response.JSON(w, r, http.StatusOK, a)
}

// Delete serves DELETE /v1/work/portal-accounts/{uuid}.
func (h *Portal) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.Delete(r.Context(), org, user, id); err != nil {
		writePortalError(w, r, err)
		return
	}
	h.record(r, &user, "deleted", id, map[string]any{})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// Organization puts the organization of the address into the request.
func (h *Portal) Organization(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, err := h.svc.Organization(r.Context(), r.PathValue("organization"))
		if err != nil {
			writePortalError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(orgctx.WithScope(r.Context(), scope)))
	})
}

type portalKey struct{}

// PortalCustomer is the signed-in customer behind Authenticate.
func PortalCustomer(ctx context.Context) (model.PortalMe, bool) {
	me, ok := ctx.Value(portalKey{}).(model.PortalMe)
	return me, ok
}

// Authenticate admits a portal session (`Authorization: Portal <token>`) of
// the organization in the request. A user's access token is refused, and a
// portal token is refused by every panel route.
func (h *Portal) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), portalScheme)
		if !ok || token == "" {
			writePortalError(w, r, model.ErrPortalSession)
			return
		}
		me, err := h.svc.Me(r.Context(), orgctx.Must(r.Context()), token)
		if err != nil {
			writePortalError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), portalKey{}, me)))
	})
}

type portalCodeInput struct {
	Email string `json:"email"`
}

type portalVerifyInput struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

// RequestCode serves POST /v1/work/portal/{organization}/auth/code.
func (h *Portal) RequestCode(w http.ResponseWriter, r *http.Request) {
	var in portalCodeInput
	if !decode(w, r, &in) || !h.allow(w, r, "portal-code", in.Email, 20, 5) {
		return
	}
	if err := h.svc.RequestCode(r.Context(), orgctx.Must(r.Context()), in.Email); err != nil {
		writePortalError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusAccepted, map[string]string{"status": "accepted"})
}

// Verify serves POST /v1/work/portal/{organization}/auth/verify.
func (h *Portal) Verify(w http.ResponseWriter, r *http.Request) {
	var in portalVerifyInput
	if !decode(w, r, &in) || !h.allow(w, r, "portal-verify", in.Email, 40, 15) {
		return
	}
	out, err := h.svc.Verify(r.Context(), orgctx.Must(r.Context()), in.Email, in.Code)
	if err != nil {
		writePortalError(w, r, err)
		return
	}
	h.record(r, nil, "signed_in", out.Account.AccountUUID, map[string]any{})
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, out)
}

// Me serves GET /v1/work/portal/{organization}/me.
func (h *Portal) Me(w http.ResponseWriter, r *http.Request) {
	me, _ := PortalCustomer(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, me)
}

// Logout serves POST /v1/work/portal/{organization}/auth/logout.
func (h *Portal) Logout(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), portalScheme)
	me, _ := PortalCustomer(r.Context())
	if err := h.svc.Logout(r.Context(), orgctx.Must(r.Context()), me, token); err != nil {
		writePortalError(w, r, err)
		return
	}
	h.record(r, nil, "signed_out", me.AccountUUID, map[string]any{})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "signed_out"})
}

// allow limits a sign-in step per client address and per portal and e-mail:
// the second one also bounds guesses that come from many addresses.
func (h *Portal) allow(w http.ResponseWriter, r *http.Request, action, email string, perIP, perEmail int) bool {
	org := strconv.FormatInt(orgctx.Must(r.Context()).ID, 10)
	ok, wait := h.limiter.Allow(r.Context(), action+"-ip", clientip.FromRequest(r), perIP, portalWindow)
	if ok {
		ok, wait = h.limiter.Allow(r.Context(), action, org+"|"+strings.ToLower(strings.TrimSpace(email)), perEmail, portalWindow)
	}
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		response.TooManyRequests(w, r, "Too many attempts, try again later")
	}
	return ok
}

func (h *Portal) record(r *http.Request, user *int64, action string, id uuid.UUID, payload map[string]any) {
	h.activity.Record(r.Context(), user, model.PortalResource+"."+action, model.PortalResource, &id, payload, r)
}

func writePortalError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrPortalNotFound), errors.Is(err, model.ErrPortalAccountNotFound), errors.Is(err, model.ErrPortalContactNotFound):
		response.RecordFailure(w, err)
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrPortalContactTaken):
		response.RecordFailure(w, err)
		taken(w, r, "contact_uuid", err)
	case errors.Is(err, model.ErrPortalEmailTaken):
		response.RecordFailure(w, err)
		taken(w, r, "email", err)
	case errors.Is(err, model.ErrPortalCode):
		response.RecordFailure(w, err)
		response.BadRequest(w, r, "INVALID_PORTAL_CODE", err.Error())
	case errors.Is(err, model.ErrPortalSession):
		response.RecordFailure(w, err)
		response.Unauthorized(w, r, err.Error())
	default:
		writeError(w, r, err)
	}
}
