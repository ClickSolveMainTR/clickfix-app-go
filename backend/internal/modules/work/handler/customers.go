package handler

import (
	"errors"
	"net/http"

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

// Customers serves the customers of a project and the link of their
// invitation (TMS-45).
type Customers struct {
	svc      *usecase.Customers
	activity *activity.Recorder
	limiter  *ratelimit.Limiter
}

// NewCustomers builds the handler.
func NewCustomers(svc *usecase.Customers, rec *activity.Recorder, limiter *ratelimit.Limiter) *Customers {
	return &Customers{svc: svc, activity: rec, limiter: limiter}
}

// List serves GET /v1/work/projects/{uuid}/customers.
func (h *Customers) List(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.List(r.Context(), org, user, id, q.Limit, q.Offset)
	if err != nil {
		writeCustomerError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Invite serves POST /v1/work/projects/{uuid}/customers.
func (h *Customers) Invite(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.CustomerInput
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	c, err := h.svc.Invite(r.Context(), orgctx.Must(r.Context()), user, id, in)
	if err != nil {
		writeCustomerError(w, r, err)
		return
	}
	h.record(r, &user, "customer_invited", id, map[string]any{"customer_uuid": c.UUID.String(), "role": c.Role})
	response.JSON(w, r, http.StatusCreated, c)
}

// Resend serves POST /v1/work/projects/{uuid}/customers/{customerUuid}/resend.
func (h *Customers) Resend(w http.ResponseWriter, r *http.Request) {
	id, customer, ok := pathPair(w, r, "customerUuid")
	if !ok {
		return
	}
	_, user := caller(r)
	c, err := h.svc.Resend(r.Context(), orgctx.Must(r.Context()), user, id, customer)
	if err != nil {
		writeCustomerError(w, r, err)
		return
	}
	h.record(r, &user, "customer_invited", id, map[string]any{"customer_uuid": c.UUID.String(), "role": c.Role})
	response.JSON(w, r, http.StatusOK, c)
}

// Delete serves DELETE /v1/work/projects/{uuid}/customers/{customerUuid}.
func (h *Customers) Delete(w http.ResponseWriter, r *http.Request) {
	id, customer, ok := pathPair(w, r, "customerUuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.Remove(r.Context(), org, user, id, customer); err != nil {
		writeCustomerError(w, r, err)
		return
	}
	h.record(r, &user, "customer_removed", id, map[string]any{"customer_uuid": customer.String()})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// Preview serves GET /v1/work/portal/{organization}/invitations/{token}.
func (h *Customers) Preview(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r) {
		return
	}
	inv, err := h.svc.Preview(r.Context(), orgctx.Must(r.Context()), r.PathValue("token"))
	if err != nil {
		writeCustomerError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, r, http.StatusOK, inv)
}

// Accept serves POST /v1/work/portal/{organization}/invitations/{token}/accept.
func (h *Customers) Accept(w http.ResponseWriter, r *http.Request) {
	var in model.AcceptInvitationInput
	if !h.allow(w, r) || !decode(w, r, &in) {
		return
	}
	out, err := h.svc.Accept(r.Context(), orgctx.Must(r.Context()), r.PathValue("token"), in)
	if err != nil {
		writeCustomerError(w, r, err)
		return
	}
	h.record(r, nil, "customer_joined", out.Project, map[string]any{"customer_uuid": out.Customer.String()})
	if out.Account != nil {
		h.activity.Record(r.Context(), nil, model.PortalResource+".created", model.PortalResource, out.Account, map[string]any{"role": model.PortalRoleOwn}, r)
	}
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "accepted"})
}

func (h *Customers) allow(w http.ResponseWriter, r *http.Request) bool {
	ok, _ := h.limiter.Allow(r.Context(), "portal-invitation-ip", clientip.FromRequest(r), 60, portalWindow)
	if !ok {
		response.TooManyRequests(w, r, "Too many attempts, try again later")
	}
	return ok
}

func (h *Customers) record(r *http.Request, user *int64, action string, project uuid.UUID, payload map[string]any) {
	h.activity.Record(r.Context(), user, model.Resource+"."+action, model.Resource, &project, payload, r)
}

func writeCustomerError(w http.ResponseWriter, r *http.Request, err error) {
	conflict := func(code string) {
		response.RecordFailure(w, err)
		response.Conflict(w, r, code, err.Error())
	}
	switch {
	case errors.Is(err, model.ErrCustomerNotFound), errors.Is(err, model.ErrInvitationNotFound):
		response.RecordFailure(w, err)
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrCustomerTaken):
		response.RecordFailure(w, err)
		taken(w, r, "email", err)
	case errors.Is(err, model.ErrInviteLimit):
		response.RecordFailure(w, err)
		response.TooManyRequests(w, r, err.Error())
	case errors.Is(err, model.ErrInvitationUsed):
		conflict("INVITATION_USED")
	case errors.Is(err, model.ErrInvitationExpired):
		conflict("INVITATION_EXPIRED")
	case errors.Is(err, model.ErrPortalAccountClosed):
		conflict("PORTAL_ACCOUNT_CLOSED")
	default:
		writePortalError(w, r, err)
	}
}
