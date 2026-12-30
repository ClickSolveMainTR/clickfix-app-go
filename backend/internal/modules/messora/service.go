// Package messora connects ClickFix organizations to Messora (MCF-2): the
// OAuth connect flow, the connection records with their numbers, the signed
// webhook endpoint and the connection lifecycle (activate, settings,
// revoke, 401 = "disconnected"). Contract: docs/integrations/messora.md.
//
// The whole module is behind MESSORA_CHANNEL_ENABLED (default off); the
// direct WhatsApp channel is untouched.
package messora

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	mc "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/messora"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Connection statuses.
const (
	StatusPending      = "pending"
	StatusActive       = "active"
	StatusDisconnected = "disconnected"
)

// Disconnect reasons beside Messora's own (disconnected, uninstalled,
// replaced, plan).
const (
	ReasonUnauthorized = "unauthorized"
	ReasonRevoked      = "revoked"
	ReasonExpired      = "expired"
	ReasonReplaced     = "replaced"
)

// Timings of the contract (§2, §5).
const (
	stateTTL         = 30 * time.Minute
	activationWindow = 30 * time.Minute
	settingsEvery    = time.Hour
	eventRetention   = 7 * 24 * time.Hour
)

// DisconnectedMessage is the channel error shown after a 401 (§8).
const DisconnectedMessage = "Bağlantı koptu, yeniden bağlayın"

// Errors.
var (
	ErrDisabled      = errors.New("messora: channel not available")
	ErrTermsRequired = errors.New("messora: the ClickFix terms must be accepted")
	ErrState         = errors.New("messora: the connect request expired or belongs to another session")
	ErrNotFound      = errors.New("messora: connection not found")
)

// ConnectError is a failed connect with a contract code (access_denied,
// invalid_grant, invalid_client, number_in_use, …).
type ConnectError struct{ Code string }

func (e *ConnectError) Error() string { return "messora: connect failed: " + e.Code }

// Instances opens a channel instance with its credentials (channels
// usecase.Service.ForWebhook).
type Instances interface {
	ForWebhook(ctx context.Context, channelType string, id uuid.UUID) (channels.Instance, channels.Adapter, error)
}

// EventHandler handles the conversation events of an active connection
// (MCF-3). Nil = they are acknowledged and dropped.
type EventHandler interface {
	HandleEvent(ctx context.Context, conn db.MessoraConnection, inst channels.Instance, env mc.Envelope) error
}

// Config configures the service.
type Config struct {
	// PublicAPIURL is the API origin Messora posts webhooks to.
	PublicAPIURL string
	// FrontendURL is the panel origin the callback returns to.
	FrontendURL string
	// Key derives the PKCE verifier from the state (APP_ENCRYPTION_KEY).
	Key string
}

// Service is the Messora connection service.
type Service struct {
	pool      *pgxpool.Pool
	q         *db.Queries
	client    *mc.Client
	vault     *channels.Vault
	instances Instances
	events    EventHandler
	cfg       Config
	pkceKey   []byte
	log       *slog.Logger
	now       func() time.Time
}

// New builds the service.
func New(pool *pgxpool.Pool, q *db.Queries, client *mc.Client, vault *channels.Vault, instances Instances, cfg Config, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	k := sha256.Sum256([]byte("clickfix/messora/pkce\n" + cfg.Key))
	cfg.PublicAPIURL = strings.TrimRight(cfg.PublicAPIURL, "/")
	return &Service{pool: pool, q: q, client: client, vault: vault, instances: instances, cfg: cfg, pkceKey: k[:], log: log, now: time.Now}
}

// WithEvents sets the conversation event handler (MCF-3).
func (s *Service) WithEvents(h EventHandler) *Service { s.events = h; return s }

// Client is the Messora client.
func (s *Service) Client() *mc.Client { return s.client }

// ---------------------------------------------------------------------------
// Connect (contract §2).

// Start records a single-use state bound to the member and organization and
// returns Messora's consent URL. The member must have accepted ClickFix's
// own terms first.
func (s *Service) Start(ctx context.Context, scope orgctx.Scope, userID int64, acceptedTerms bool) (string, error) {
	if !s.client.Configured() {
		return "", ErrDisabled
	}
	if !acceptedTerms {
		return "", ErrTermsRequired
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	state := base64.RawURLEncoding.EncodeToString(raw[:])
	now := s.now()
	if err := s.q.InsertMessoraOAuthState(ctx, db.InsertMessoraOAuthStateParams{
		StateHash: stateHash(state), OrganizationID: scope.ID, UserID: userID,
		TermsAcceptedAt: ts(now), ExpiresAt: ts(now.Add(stateTTL)),
	}); err != nil {
		return "", err
	}
	return s.client.AuthorizeURL(mc.AuthorizeRequest{
		State: state, CodeChallenge: challenge(s.verifier(state)),
		OrganizationID: scope.UUID.String(), OrganizationName: scope.Name,
	}), nil
}

// CallbackInput is the query of the callback.
type CallbackInput struct {
	Code, State, Error, Issuer string
}

// Callback finishes the connect: the code is exchanged for the key, the
// webhook endpoint registered, the settings read and the test event asked
// for. The connection stays pending until the signed test event arrives.
func (s *Service) Callback(ctx context.Context, userID int64, in CallbackInput) (db.MessoraConnection, error) {
	if in.State == "" {
		return db.MessoraConnection{}, ErrState
	}
	st, err := s.q.ClaimMessoraOAuthState(ctx, stateHash(in.State))
	if err != nil || st.UserID != userID {
		return db.MessoraConnection{}, ErrState
	}
	if in.Error != "" {
		return db.MessoraConnection{}, &ConnectError{Code: knownCode(in.Error)}
	}
	if in.Issuer != "" && strings.TrimRight(in.Issuer, "/") != s.client.Issuer() {
		return db.MessoraConnection{}, &ConnectError{Code: mc.CodeInvalidGrant}
	}
	if in.Code == "" {
		return db.MessoraConnection{}, &ConnectError{Code: mc.CodeInvalidGrant}
	}
	org, err := s.q.GetOrganizationByID(ctx, st.OrganizationID)
	if err != nil {
		return db.MessoraConnection{}, ErrState
	}
	grant, err := s.client.ExchangeCode(ctx, in.Code, s.verifier(in.State))
	if err != nil {
		s.log.Warn("messora_token_failed", "organization", st.OrganizationID, "code", mc.ErrorCode(err))
		if code := mc.ErrorCode(err); code != "" {
			return db.MessoraConnection{}, &ConnectError{Code: knownCode(code)}
		}
		return db.MessoraConnection{}, &ConnectError{Code: "unavailable"}
	}
	conn, err := s.store(ctx, st, org, grant)
	if err != nil {
		// Nothing is kept on our side: let Messora drop the key too.
		if rerr := s.client.Revoke(ctx, grant.APIKey, grant.ConnectionID); rerr != nil {
			s.log.Warn("messora_revoke_failed", "connection", grant.ConnectionID, "error", rerr)
		}
		return db.MessoraConnection{}, err
	}
	return conn, nil
}

// store keeps a granted connection: channel instance with the sealed key and
// webhook secret, connection row, numbers (closed until activation), then
// asks for webhook.test.
func (s *Service) store(ctx context.Context, st db.MessoraOauthState, org db.Organization, g mc.Grant) (db.MessoraConnection, error) {
	if g.OrganizationID != "" && g.OrganizationID != org.Uuid.String() {
		return db.MessoraConnection{}, &ConnectError{Code: mc.CodeInvalidGrant}
	}
	connID, err1 := uuid.Parse(g.ConnectionID)
	wsID, err2 := uuid.Parse(g.Workspace.ID)
	if err1 != nil || err2 != nil {
		return db.MessoraConnection{}, &ConnectError{Code: mc.CodeInvalidGrant}
	}
	id := uuid.New()
	api := s.client.API(g.APIBase, g.APIKey)
	ep, err := api.CreateWebhookEndpoint(ctx, s.WebhookURL(id), "clickfix-endpoint-"+id.String())
	if err != nil {
		return db.MessoraConnection{}, s.apiErr(err)
	}
	settings, err := api.Connection(ctx)
	if err != nil {
		return db.MessoraConnection{}, s.apiErr(err)
	}
	sealed, err := s.vault.Seal(org.ID, id, channels.Credentials{mc.FieldAPIKey: g.APIKey, mc.FieldWebhookSecret: ep.Secret})
	if err != nil {
		return db.MessoraConnection{}, err
	}
	name := "Messora"
	if w := strings.TrimSpace(g.Workspace.Name); w != "" {
		name = truncate("Messora · "+w, 120)
	}
	instSettings, _ := json.Marshal(map[string]any{"connection": "messora", "workspace_name": g.Workspace.Name})
	epID, _ := uuid.Parse(ep.ID)
	var conn db.MessoraConnection
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inst, err := q.InsertChannelInstance(ctx, db.InsertChannelInstanceParams{
			Uuid: id, OrganizationID: org.ID, ChannelType: mc.Type, Name: name, Status: "paused",
			ExternalID: pgtype.Text{String: g.ConnectionID, Valid: true}, CredentialsEnc: sealed, Settings: instSettings,
			CreatedBy: pgtype.Int8{Int64: st.UserID, Valid: true},
		})
		if err != nil {
			return err
		}
		conn, err = q.InsertMessoraConnection(ctx, db.InsertMessoraConnectionParams{
			Uuid: id, OrganizationID: org.ID, ChannelInstanceID: inst.ID, ConnectionID: connID, WorkspaceID: wsID,
			WorkspaceName: g.Workspace.Name, ApiBase: strings.TrimRight(g.APIBase, "/"), Scopes: nonNilStrings(g.Scopes),
			SettingsVersion: settings.SettingsVersion, TermsAcceptedAt: st.TermsAcceptedAt,
			CreatedBy: pgtype.Int8{Int64: st.UserID, Valid: true},
		})
		if err != nil {
			return err
		}
		if ep.ID != "" && epID != uuid.Nil {
			if err := q.SetMessoraWebhookEndpoint(ctx, db.SetMessoraWebhookEndpointParams{ID: conn.ID, WebhookEndpointID: pgtype.UUID{Bytes: epID, Valid: true}}); err != nil {
				return err
			}
			conn.WebhookEndpointID = pgtype.UUID{Bytes: epID, Valid: true}
		}
		return writeNumbers(ctx, q, conn, settings.Numbers)
	})
	if err != nil {
		return db.MessoraConnection{}, err
	}
	if err := api.TestWebhookEndpoint(ctx, ep.ID); err != nil {
		// Not fatal: the member can ask again ("refresh") within 30 minutes.
		s.log.Warn("messora_webhook_test_failed", "connection", conn.Uuid, "code", mc.ErrorCode(err))
	}
	return conn, nil
}

// WebhookURL is the endpoint Messora posts a connection's events to.
func (s *Service) WebhookURL(id uuid.UUID) string {
	return s.cfg.PublicAPIURL + "/v1/webhooks/channels/messora/" + id.String()
}

// verifier derives the PKCE code_verifier from the state (43 characters of
// base64url), so no verifier is ever stored.
func (s *Service) verifier(state string) string {
	m := hmac.New(sha256.New, s.pkceKey)
	m.Write([]byte(state))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func stateHash(state string) []byte {
	sum := sha256.Sum256([]byte("messora-state\n" + state))
	return sum[:]
}

// knownCode keeps the contract's connect codes and folds anything else.
func knownCode(code string) string {
	switch code {
	case mc.CodeAccessDenied, mc.CodeInvalidGrant, mc.CodeInvalidClient, mc.CodeNumberInUse, mc.CodeFeatureNotInPlan:
		return code
	}
	return "unavailable"
}

func (s *Service) apiErr(err error) error {
	if code := mc.ErrorCode(err); code != "" {
		return &ConnectError{Code: knownCode(code)}
	}
	return &ConnectError{Code: "unavailable"}
}

// ---------------------------------------------------------------------------
// Webhooks (contract §5).

// HandleWebhook verifies and handles one delivery; it returns the HTTP
// status to answer with (410 closes the endpoint at Messora).
func (s *Service) HandleWebhook(ctx context.Context, id uuid.UUID, r *http.Request, body []byte) int {
	conn, err := s.q.GetMessoraConnectionByUUID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return http.StatusNotFound
		}
		return http.StatusInternalServerError
	}
	inst, adapter, err := s.instances.ForWebhook(ctx, mc.Type, id)
	if err != nil {
		// Deleted instance (expired pending connection): stop deliveries.
		return http.StatusGone
	}
	if err := adapter.VerifyWebhook(r, body, inst); err != nil {
		s.log.Warn("messora_webhook_rejected", "connection", id)
		return http.StatusUnauthorized
	}
	if conn.Status == StatusDisconnected {
		return http.StatusGone
	}
	var env mc.Envelope
	if err := json.Unmarshal(body, &env); err != nil || env.Type == "" {
		return http.StatusBadRequest
	}
	eventID, err := uuid.Parse(env.ID)
	if err != nil {
		return http.StatusBadRequest
	}
	n, err := s.q.ClaimMessoraWebhookEvent(ctx, db.ClaimMessoraWebhookEventParams{EventID: eventID, ConnectionID: conn.ID, EventType: env.Type})
	if err != nil {
		return http.StatusInternalServerError
	}
	if n == 0 {
		return http.StatusOK // already handled
	}
	if err := s.dispatch(ctx, conn, inst, env); err != nil {
		s.log.Error("messora_webhook_failed", "connection", id, "type", env.Type, "error", err)
		_ = s.q.ReleaseMessoraWebhookEvent(ctx, eventID)
		return http.StatusInternalServerError
	}
	return http.StatusOK
}

func (s *Service) dispatch(ctx context.Context, conn db.MessoraConnection, inst channels.Instance, env mc.Envelope) error {
	switch env.Type {
	case "webhook.test":
		if conn.Status == StatusPending {
			return s.activate(ctx, conn, inst)
		}
		return nil
	case "connection.updated":
		var c mc.Connection
		if err := json.Unmarshal(env.Data, &c); err != nil {
			return nil // unreadable payload: nothing to apply, do not retry
		}
		return s.applySettings(ctx, conn, c, true)
	case "connection.revoked":
		var rv mc.Revoked
		_ = json.Unmarshal(env.Data, &rv)
		reason := rv.Reason
		switch reason {
		case "disconnected", "uninstalled", "replaced", "plan":
		default:
			reason = "disconnected"
		}
		_, err := s.disconnect(ctx, conn, reason, revokedMessage(reason))
		return err
	}
	if conn.Status != StatusActive || s.events == nil {
		return nil
	}
	return s.events.HandleEvent(ctx, conn, inst, env)
}

// activate switches a pending connection on after its signed test event: it
// replaces the organization's older connection to the same workspace and
// opens its numbers.
func (s *Service) activate(ctx context.Context, conn db.MessoraConnection, inst channels.Instance) error {
	api := s.client.API(conn.ApiBase, inst.Credentials[mc.FieldAPIKey])
	if err := api.Activate(ctx); err != nil {
		if mc.IsUnauthorized(err) {
			_, derr := s.disconnect(ctx, conn, ReasonUnauthorized, DisconnectedMessage)
			return derr
		}
		var ae *mc.APIError
		if errors.As(err, &ae) && ae.Status < 500 && ae.Status != http.StatusTooManyRequests {
			_ = s.q.SetMessoraChannelStatus(ctx, db.SetMessoraChannelStatusParams{Status: "paused", Error: "Messora: " + ae.Code, OrganizationID: conn.OrganizationID, ID: conn.ChannelInstanceID})
			return nil
		}
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		locked, err := q.LockMessoraConnection(ctx, conn.ID)
		if err != nil {
			return err
		}
		if locked.Status != StatusPending {
			return nil
		}
		old, err := q.ListMessoraReplaced(ctx, db.ListMessoraReplacedParams{OrganizationID: conn.OrganizationID, WorkspaceID: conn.WorkspaceID, ID: conn.ID})
		if err != nil {
			return err
		}
		for _, o := range old {
			if err := disconnectTx(ctx, q, o, ReasonReplaced, ""); err != nil {
				return err
			}
		}
		if _, err := q.ActivateMessoraConnection(ctx, conn.ID); err != nil {
			return err
		}
		if _, err := q.ActivateMessoraNumbers(ctx, conn.ID); err != nil {
			return err
		}
		return q.SetMessoraChannelStatus(ctx, db.SetMessoraChannelStatusParams{Status: "active", OrganizationID: conn.OrganizationID, ID: conn.ChannelInstanceID})
	})
}

// applySettings stores GET /connection (or connection.updated). An event is
// applied only when its settings_version is newer.
func (s *Service) applySettings(ctx context.Context, conn db.MessoraConnection, c mc.Connection, onlyNewer bool) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		locked, err := q.LockMessoraConnection(ctx, conn.ID)
		if err != nil {
			return err
		}
		if locked.Status == StatusDisconnected {
			return nil
		}
		if c.SettingsVersion < locked.SettingsVersion || (onlyNewer && c.SettingsVersion == locked.SettingsVersion) {
			return q.TouchMessoraSettingsChecked(ctx, conn.ID)
		}
		if err := writeNumbers(ctx, q, locked, c.Numbers); err != nil {
			return err
		}
		if locked.Status == StatusActive {
			if _, err := q.ActivateMessoraNumbers(ctx, conn.ID); err != nil {
				return err
			}
		}
		return q.SetMessoraSettingsVersion(ctx, db.SetMessoraSettingsVersionParams{ID: conn.ID, SettingsVersion: c.SettingsVersion})
	})
}

// writeNumbers makes the connection's numbers exactly the open ones.
func writeNumbers(ctx context.Context, q *db.Queries, conn db.MessoraConnection, nums []mc.Number) error {
	keep := []uuid.UUID{}
	for _, n := range nums {
		id, err := uuid.Parse(n.ID)
		if err != nil {
			continue
		}
		keep = append(keep, id)
		if _, err := q.UpsertMessoraNumber(ctx, db.UpsertMessoraNumberParams{
			ConnectionID: conn.ID, OrganizationID: conn.OrganizationID, PhoneNumberID: id,
			DisplayPhoneNumber: n.DisplayPhoneNumber, VerifiedName: n.VerifiedName,
			AiReplies: owner(n.AIReplies), Automations: owner(n.Automations),
		}); err != nil {
			return err
		}
	}
	return q.DeleteMessoraNumbersExcept(ctx, db.DeleteMessoraNumbersExceptParams{ConnectionID: conn.ID, Keep: keep})
}

func owner(v string) string {
	switch v {
	case mc.OwnerClickFix, mc.OwnerOff:
		return v
	}
	return mc.OwnerMessora
}

// disconnect ends a connection on our side (its numbers close, the channel
// shows the message). Conversations stay, under the standard retention.
func (s *Service) disconnect(ctx context.Context, conn db.MessoraConnection, reason, message string) (bool, error) {
	done := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		locked, err := q.LockMessoraConnection(ctx, conn.ID)
		if err != nil {
			return err
		}
		if locked.Status == StatusDisconnected {
			return nil
		}
		done = true
		return disconnectTx(ctx, q, locked, reason, message)
	})
	return done, err
}

func disconnectTx(ctx context.Context, q *db.Queries, conn db.MessoraConnection, reason, message string) error {
	if _, err := q.DisconnectMessoraConnection(ctx, db.DisconnectMessoraConnectionParams{ID: conn.ID, Reason: reason}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err := q.DeactivateMessoraNumbers(ctx, conn.ID); err != nil {
		return err
	}
	if message == "" {
		message = revokedMessage(reason)
	}
	return q.SetMessoraChannelStatus(ctx, db.SetMessoraChannelStatusParams{Status: "disconnected", Error: message, OrganizationID: conn.OrganizationID, ID: conn.ChannelInstanceID})
}

func revokedMessage(reason string) string {
	switch reason {
	case ReasonUnauthorized:
		return DisconnectedMessage
	case "plan":
		return "Messora paketiniz API'yi içermiyor"
	case ReasonReplaced:
		return "Bu bağlantının yerine yenisi kuruldu"
	case ReasonRevoked:
		return "Bağlantı ClickFix'ten kaldırıldı"
	case ReasonExpired:
		return "Bağlantı 30 dakika içinde tamamlanmadı"
	}
	return DisconnectedMessage
}

// Unauthorized marks a connection "disconnected" after a 401 from any
// Messora call (contract §8). MCF-3's sender calls it too.
func (s *Service) Unauthorized(ctx context.Context, conn db.MessoraConnection) error {
	_, err := s.disconnect(ctx, conn, ReasonUnauthorized, DisconnectedMessage)
	return err
}

// ---------------------------------------------------------------------------
// Panel.

// View is a connection as the panel shows it.
type View struct {
	UUID             uuid.UUID    `json:"uuid"`
	ChannelUUID      uuid.UUID    `json:"channel_uuid"`
	Status           string       `json:"status"`
	Workspace        mc.Workspace `json:"workspace"`
	Numbers          []NumberView `json:"numbers"`
	DisconnectReason string       `json:"disconnect_reason"`
	ActivatedAt      *time.Time   `json:"activated_at"`
	DisconnectedAt   *time.Time   `json:"disconnected_at"`
	CreatedAt        time.Time    `json:"created_at"`
}

// NumberView is a number of a connection.
type NumberView struct {
	PhoneNumberID      uuid.UUID `json:"phone_number_id"`
	DisplayPhoneNumber string    `json:"display_phone_number"`
	VerifiedName       string    `json:"verified_name"`
	AIReplies          string    `json:"ai_replies"`
	Automations        string    `json:"automations"`
	Active             bool      `json:"active"`
}

// List returns the organization's connections (disconnected ones for 30 days).
func (s *Service) List(ctx context.Context, orgID int64) ([]View, error) {
	rows, err := s.q.ListMessoraConnections(ctx, orgID)
	if err != nil {
		return nil, err
	}
	nums, err := s.q.ListMessoraNumbersForOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	byConn := map[int64][]NumberView{}
	for _, n := range nums {
		byConn[n.ConnectionID] = append(byConn[n.ConnectionID], NumberView{
			PhoneNumberID: n.PhoneNumberID, DisplayPhoneNumber: n.DisplayPhoneNumber, VerifiedName: n.VerifiedName,
			AIReplies: n.AiReplies, Automations: n.Automations, Active: n.Active,
		})
	}
	out := make([]View, 0, len(rows))
	for _, c := range rows {
		out = append(out, view(c, byConn[c.ID]))
	}
	return out, nil
}

// Get returns one connection of the organization.
func (s *Service) Get(ctx context.Context, orgID int64, id uuid.UUID) (View, error) {
	c, err := s.q.GetMessoraConnectionForOrg(ctx, db.GetMessoraConnectionForOrgParams{OrganizationID: orgID, Uuid: id})
	if err != nil {
		return View{}, ErrNotFound
	}
	nums, err := s.q.ListMessoraNumbers(ctx, c.ID)
	if err != nil {
		return View{}, err
	}
	nv := []NumberView{}
	for _, n := range nums {
		nv = append(nv, NumberView{PhoneNumberID: n.PhoneNumberID, DisplayPhoneNumber: n.DisplayPhoneNumber, VerifiedName: n.VerifiedName, AIReplies: n.AiReplies, Automations: n.Automations, Active: n.Active})
	}
	return view(c, nv), nil
}

func view(c db.MessoraConnection, nums []NumberView) View {
	if nums == nil {
		nums = []NumberView{}
	}
	return View{
		UUID: c.Uuid, ChannelUUID: c.Uuid, Status: c.Status, Workspace: mc.Workspace{ID: c.WorkspaceID.String(), Name: c.WorkspaceName},
		Numbers: nums, DisconnectReason: c.DisconnectReason, ActivatedAt: tptr(c.ActivatedAt), DisconnectedAt: tptr(c.DisconnectedAt),
		CreatedAt: c.CreatedAt.Time,
	}
}

// Refresh reads GET /connection again; a pending connection asks for
// webhook.test once more.
func (s *Service) Refresh(ctx context.Context, orgID int64, id uuid.UUID) (View, error) {
	conn, err := s.q.GetMessoraConnectionForOrg(ctx, db.GetMessoraConnectionForOrgParams{OrganizationID: orgID, Uuid: id})
	if err != nil {
		return View{}, ErrNotFound
	}
	if conn.Status != StatusDisconnected {
		if err := s.refresh(ctx, conn); err != nil {
			return View{}, err
		}
	}
	return s.Get(ctx, orgID, id)
}

func (s *Service) refresh(ctx context.Context, conn db.MessoraConnection) error {
	inst, _, err := s.instances.ForWebhook(ctx, mc.Type, conn.Uuid)
	if err != nil {
		return ErrNotFound
	}
	api := s.client.API(conn.ApiBase, inst.Credentials[mc.FieldAPIKey])
	c, err := api.Connection(ctx)
	if err != nil {
		if mc.IsUnauthorized(err) {
			return s.Unauthorized(ctx, conn)
		}
		return &ConnectError{Code: knownCode(mc.ErrorCode(err))}
	}
	if err := s.applySettings(ctx, conn, c, false); err != nil {
		return err
	}
	if conn.Status == StatusPending && conn.WebhookEndpointID.Valid {
		if err := api.TestWebhookEndpoint(ctx, uuid.UUID(conn.WebhookEndpointID.Bytes).String()); err != nil {
			if mc.IsUnauthorized(err) {
				return s.Unauthorized(ctx, conn)
			}
			s.log.Warn("messora_webhook_test_failed", "connection", conn.Uuid, "code", mc.ErrorCode(err))
		}
	}
	return nil
}

// Revoke ends a connection from ClickFix: Messora is told (POST
// /connect/revoke) and the channel stops. A 401 means Messora already
// dropped it.
func (s *Service) Revoke(ctx context.Context, orgID int64, id uuid.UUID) (View, error) {
	conn, err := s.q.GetMessoraConnectionForOrg(ctx, db.GetMessoraConnectionForOrgParams{OrganizationID: orgID, Uuid: id})
	if err != nil {
		return View{}, ErrNotFound
	}
	if err := s.revoke(ctx, conn, ReasonRevoked); err != nil {
		return View{}, err
	}
	return s.Get(ctx, orgID, id)
}

func (s *Service) revoke(ctx context.Context, conn db.MessoraConnection, reason string) error {
	if conn.Status == StatusDisconnected {
		return nil
	}
	if inst, _, err := s.instances.ForWebhook(ctx, mc.Type, conn.Uuid); err == nil {
		if err := s.client.Revoke(ctx, inst.Credentials[mc.FieldAPIKey], conn.ConnectionID.String()); err != nil && !mc.IsUnauthorized(err) {
			var ae *mc.APIError
			if !errors.As(err, &ae) || ae.Status >= 500 {
				return fmt.Errorf("messora: revoke: %w", err)
			}
			s.log.Warn("messora_revoke_refused", "connection", conn.Uuid, "code", ae.Code)
		}
	}
	_, err := s.disconnect(ctx, conn, reason, "")
	return err
}

// OrganizationDeleted revokes every connection of a deleted organization.
func (s *Service) OrganizationDeleted(ctx context.Context, orgID int64) error {
	rows, err := s.q.ListMessoraConnectionsToRevoke(ctx, orgID)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range rows {
		if err := s.revoke(ctx, c, ReasonRevoked); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Sweep is the periodic job: drop connections not activated within 30
// minutes, read settings once an hour, purge old states and event ids.
func (s *Service) Sweep(ctx context.Context) error {
	now := s.now()
	stale, err := s.q.ListStaleMessoraPending(ctx, ts(now.Add(-activationWindow)))
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range stale {
		if err := s.revoke(ctx, c, ReasonExpired); err != nil {
			errs = append(errs, err)
			continue
		}
		if _, err := s.q.SoftDeleteChannelInstance(ctx, db.SoftDeleteChannelInstanceParams{OrganizationID: c.OrganizationID, ID: c.ChannelInstanceID}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			errs = append(errs, err)
		}
	}
	due, err := s.q.ListMessoraSettingsDue(ctx, ts(now.Add(-settingsEvery)))
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, c := range due {
		if err := s.refresh(ctx, c); err != nil {
			s.log.Warn("messora_settings_failed", "connection", c.Uuid, "error", err)
			_ = s.q.TouchMessoraSettingsChecked(ctx, c.ID)
		}
	}
	if _, err := s.q.DeleteExpiredMessoraOAuthStates(ctx); err != nil {
		errs = append(errs, err)
	}
	if _, err := s.q.PurgeMessoraWebhookEvents(ctx, ts(now.Add(-eventRetention))); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// IsUniqueViolation reports a unique index conflict (a number already open
// elsewhere when two activations race).
func IsUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func tptr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
