package messora

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/middleware"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Error codes of the Messora endpoints.
const (
	CodeUnavailable   = "CHANNEL_NOT_AVAILABLE"
	CodeTermsRequired = "MESSORA_TERMS_REQUIRED"
	CodeConnectFailed = "MESSORA_CONNECT_FAILED"
)

// ChannelsPath is the panel page the callback returns to.
const ChannelsPath = "/channels"

const maxWebhookBytes = 5 << 20

// Handler serves the Messora routes. A nil service (channel off) answers
// the panel with enabled=false and everything else with 404.
type Handler struct {
	svc      *Service
	activity *activity.Recorder
	log      *slog.Logger
}

// NewHandler builds the handler; svc may be nil.
func NewHandler(svc *Service, rec *activity.Recorder, log *slog.Logger) *Handler {
	if log == nil {
		log = slog.Default()
	}
	return &Handler{svc: svc, activity: rec, log: log}
}

// RegisterRoutes mounts the Messora routes (MCF-2).
func RegisterRoutes(mux *http.ServeMux, h *Handler, tokens *jwt.Manager, loader middleware.IdentityLoader, resolver orgctx.Resolver) {
	if resolver == nil {
		return
	}
	authn := middleware.Authenticate(tokens, loader)
	org := middleware.RequireOrganization(resolver)
	read := middleware.RequireTenantPermission(rbac.PermTenantChannelsRead)
	manage := middleware.RequireTenantPermission(rbac.PermTenantChannelsManage)
	route := func(pattern string, fn http.HandlerFunc, guard func(http.Handler) http.Handler) {
		mux.Handle(pattern, middleware.Chain(fn, authn, org, guard))
	}
	route("GET /v1/tenant/channels/messora/connections", h.List, read)
	route("POST /v1/tenant/channels/messora/connect", h.Connect, manage)
	route("GET /v1/tenant/channels/messora/connections/{uuid}", h.Get, read)
	route("POST /v1/tenant/channels/messora/connections/{uuid}/refresh", h.Refresh, manage)
	route("DELETE /v1/tenant/channels/messora/connections/{uuid}", h.Revoke, manage)
	// The browser returns here from Messora (registered redirect_uri, through
	// the same-origin /api proxy). The state binds it to the member and the
	// organization that started the connect.
	mux.Handle("GET /v1/channels/messora/oauth/callback", middleware.Chain(http.HandlerFunc(h.Callback), authn))
	if h.svc != nil {
		// More specific than /v1/webhooks/channels/{type}/{instance}.
		mux.Handle("POST /v1/webhooks/channels/messora/{instance}", http.HandlerFunc(h.Webhook))
	}
}

type listResponse struct {
	Enabled     bool   `json:"enabled"`
	Connections []View `json:"connections"`
}

// List returns the organization's Messora connections.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		response.JSON(w, r, http.StatusOK, listResponse{Enabled: false, Connections: []View{}})
		return
	}
	scope, _ := orgctx.From(r.Context())
	out, err := h.svc.List(r.Context(), scope.ID)
	if err != nil {
		response.InternalErr(w, r, err, "")
		return
	}
	response.JSON(w, r, http.StatusOK, listResponse{Enabled: true, Connections: out})
}

type connectRequest struct {
	AcceptTerms bool `json:"accept_terms"`
}

// Connect starts the OAuth flow and returns Messora's consent URL.
func (h *Handler) Connect(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		unavailable(w, r)
		return
	}
	var req connectRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		response.BadRequest(w, r, response.CodeValidationError, "Invalid JSON body")
		return
	}
	scope, _ := orgctx.From(r.Context())
	actor := authctx.MustPrincipal(r.Context()).UserInternal
	u, err := h.svc.Start(r.Context(), scope, actor, req.AcceptTerms)
	switch {
	case errors.Is(err, ErrTermsRequired):
		response.ValidationError(w, r, []response.Detail{{Field: "accept_terms", Message: "The ClickFix terms must be accepted"}})
		return
	case errors.Is(err, ErrDisabled):
		unavailable(w, r)
		return
	case err != nil:
		response.InternalErr(w, r, err, "")
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]string{"url": u})
}

type callbackResponse struct {
	RedirectTo string `json:"redirect_to"`
}

// Callback finishes the connect and tells the browser where to go: the
// channels page with ?messora=pending&connection=… or ?messora_error=<code>.
func (h *Handler) Callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back := url.Values{}
	if h.svc == nil {
		back.Set("messora_error", "unavailable")
	} else {
		actor := authctx.MustPrincipal(r.Context()).UserInternal
		conn, err := h.svc.Callback(r.Context(), actor, CallbackInput{
			Code: q.Get("code"), State: q.Get("state"), Error: q.Get("error"), Issuer: q.Get("iss"),
		})
		var ce *ConnectError
		switch {
		case err == nil:
			back.Set("messora", "pending")
			back.Set("connection", conn.Uuid.String())
			h.record(r, conn.OrganizationID, actor, "channels.messora.connected", conn.Uuid)
		case errors.Is(err, ErrState):
			back.Set("messora_error", "state")
		case errors.As(err, &ce):
			back.Set("messora_error", ce.Code)
		default:
			h.log.Error("messora_callback_failed", "error", err)
			back.Set("messora_error", "unavailable")
		}
	}
	response.JSON(w, r, http.StatusOK, callbackResponse{RedirectTo: ChannelsPath + "?" + back.Encode()})
}

// Get returns one connection.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	h.withConnection(w, r, func(ctx context.Context, orgID int64, id uuid.UUID) (View, error) {
		return h.svc.Get(ctx, orgID, id)
	})
}

// Refresh reads the settings again (and asks for webhook.test while pending).
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	h.withConnection(w, r, func(ctx context.Context, orgID int64, id uuid.UUID) (View, error) {
		return h.svc.Refresh(ctx, orgID, id)
	})
}

// Revoke disconnects a connection from ClickFix.
func (h *Handler) Revoke(w http.ResponseWriter, r *http.Request) {
	h.withConnection(w, r, func(ctx context.Context, orgID int64, id uuid.UUID) (View, error) {
		v, err := h.svc.Revoke(ctx, orgID, id)
		if err == nil {
			h.record(r, orgID, authctx.MustPrincipal(ctx).UserInternal, "channels.messora.revoked", id)
		}
		return v, err
	})
}

func (h *Handler) withConnection(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, orgID int64, id uuid.UUID) (View, error)) {
	if h.svc == nil {
		unavailable(w, r)
		return
	}
	id, err := uuid.Parse(r.PathValue("uuid"))
	if err != nil {
		response.NotFound(w, r, "Connection not found")
		return
	}
	scope, _ := orgctx.From(r.Context())
	v, err := fn(r.Context(), scope.ID, id)
	var ce *ConnectError
	switch {
	case err == nil:
		response.JSON(w, r, http.StatusOK, v)
	case errors.Is(err, ErrNotFound), errors.Is(err, pgx.ErrNoRows):
		response.NotFound(w, r, "Connection not found")
	case errors.As(err, &ce):
		response.ErrorWithDetails(w, r, http.StatusBadGateway, CodeConnectFailed, "Messora could not complete the request", []response.Detail{{Message: ce.Code}})
	default:
		response.InternalErr(w, r, err, "")
	}
}

// Webhook receives a Messora delivery. The body is answered with a plain
// status; Messora only reads the code.
func (h *Handler) Webhook(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("instance"))
	if err != nil {
		response.NotFound(w, r, "Unknown channel webhook")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBytes))
	if err != nil {
		response.Error(w, r, http.StatusRequestEntityTooLarge, response.CodeValidationError, "Webhook body too large")
		return
	}
	status := h.svc.HandleWebhook(r.Context(), id, r, body)
	switch status {
	case http.StatusOK:
		response.JSON(w, r, http.StatusOK, map[string]bool{"received": true})
	case http.StatusUnauthorized:
		response.Unauthorized(w, r, "Webhook signature invalid")
	case http.StatusNotFound:
		response.NotFound(w, r, "Unknown channel webhook")
	case http.StatusGone:
		response.Error(w, r, http.StatusGone, "CHANNEL_DISCONNECTED", "This connection has ended")
	case http.StatusBadRequest:
		response.BadRequest(w, r, response.CodeValidationError, "Unreadable webhook")
	default:
		response.Internal(w, r, "Webhook could not be processed")
	}
}

func (h *Handler) record(r *http.Request, orgID, actor int64, action string, id uuid.UUID) {
	if h.activity == nil {
		return
	}
	h.activity.Record(r.Context(), &actor, action, "channels", &id, map[string]any{"type": "messora", "organization_id": orgID}, r)
}

func unavailable(w http.ResponseWriter, r *http.Request) {
	response.Error(w, r, http.StatusNotFound, CodeUnavailable, "This channel is not available")
}

// Hooks revokes Messora connections when an organization is deleted
// (contract §2). Service is set once the inbox is built.
type Hooks struct{ Service *Service }

// OnCreated implements the organizations hook (nothing to do).
func (Hooks) OnCreated(context.Context, pgx.Tx, orgmodel.Organization, orgmodel.User) error {
	return nil
}

// OnDeleted revokes the organization's connections; failures are logged,
// they never block the deletion.
func (h *Hooks) OnDeleted(ctx context.Context, org orgmodel.Organization) error {
	if h == nil || h.Service == nil {
		return nil
	}
	if err := h.Service.OrganizationDeleted(ctx, org.ID); err != nil {
		h.Service.log.Warn("messora_org_revoke_failed", "organization", org.ID, "error", err)
	}
	return nil
}
