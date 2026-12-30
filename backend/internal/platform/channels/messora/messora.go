// Package messora is the Messora channel (MCF-2): WhatsApp through Messora,
// the company's own WhatsApp product, under the shared contract v1 (draft 2,
// docs/integrations/messora.md).
//
// A connection links one Messora workspace to one ClickFix organization. It
// is made with OAuth code + PKCE (S256): the browser goes to Messora's
// consent page, comes back to /api/v1/channels/messora/oauth/callback, and
// the server exchanges the code for a connection-scoped API key. Messora
// then posts signed events to /v1/webhooks/channels/messora/{uuid}.
//
// This package holds the HTTP client (OAuth and the connection API), the
// webhook signature check and the channel Adapter. The connection lifecycle
// lives in internal/modules/messora.
package messora

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
)

// Type is the channel type code.
const Type = "messora"

// Credential fields sealed in the channel instance.
const (
	FieldAPIKey        = "api_key"
	FieldWebhookSecret = "webhook_secret"
)

// Defaults of the production Messora (contract §2).
const (
	DefaultBaseURL  = "https://app.messora.tech"
	DefaultClientID = "clickfix"
	// Issuer is the iss a callback carries.
	Issuer = "https://app.messora.tech"
)

// Scopes ClickFix asks for (contract §3); campaigns.start never.
var Scopes = []string{
	"conversations.read_all", "conversations.reply", "conversations.assign", "contacts.read",
	"templates.read", "messages.send", "webhooks.manage",
}

// EventTypes are the webhook events a connection's endpoint receives
// (contract §5).
var EventTypes = []string{
	"message.received", "message.sent", "message.status", "message.media_stored",
	"conversation.closed", "conversation.reopened", "conversation.assigned", "conversation.automatic_replies_changed",
	"contact.opted_out", "contact.opted_in", "contact.updated", "contact.deleted",
	"connection.updated", "connection.revoked",
}

// Automatic reply owners of a number (contract §4).
const (
	OwnerMessora  = "messora"
	OwnerClickFix = "clickfix"
	OwnerOff      = "off"
)

// Error codes Messora answers with (contract §8).
const (
	CodeFeatureNotInPlan         = "FEATURE_NOT_IN_PLAN"
	CodeAutomaticRepliesNotOwned = "AUTOMATIC_REPLIES_NOT_OWNED"
	CodeAutomaticRepliesPaused   = "AUTOMATIC_REPLIES_PAUSED"
	CodeConversationAdvanced     = "CONVERSATION_ADVANCED"
	CodeChannelDisconnected      = "channel_disconnected"
	CodeMediaNotStored           = "MEDIA_NOT_STORED"
	CodeOutsideServiceWindow     = "OUTSIDE_SERVICE_WINDOW"
	CodeContactOptedOut          = "CONTACT_OPTED_OUT"
	CodeSenderRequired           = "SENDER_REQUIRED"
	// Connect errors (callback ?error= or token endpoint).
	CodeAccessDenied  = "access_denied"
	CodeInvalidGrant  = "invalid_grant"
	CodeInvalidClient = "invalid_client"
	CodeNumberInUse   = "number_in_use"
)

// Config is the OAuth client of this ClickFix deployment. ClientSecret
// comes only from the environment (MESSORA_CLIENT_SECRET).
type Config struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	RedirectURI  string
	HTTP         *http.Client
}

// Client talks to Messora.
type Client struct {
	cfg  Config
	http *http.Client
}

// New builds the client with defaults filled in.
func New(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.ClientID == "" {
		cfg.ClientID = DefaultClientID
	}
	h := cfg.HTTP
	if h == nil {
		h = &http.Client{Timeout: 8 * time.Second}
	}
	return &Client{cfg: cfg, http: h}
}

// Configured reports whether the client can exchange codes.
func (c *Client) Configured() bool {
	return c != nil && c.cfg.ClientSecret != "" && c.cfg.RedirectURI != ""
}

// Issuer is the iss a callback must carry (RFC 9207): the Messora origin.
func (c *Client) Issuer() string { return c.cfg.BaseURL }

// ClientID is the OAuth client id (clickfix, clickfix-dev).
func (c *Client) ClientID() string { return c.cfg.ClientID }

// APIError is an error answer of Messora ({"error":{"code","message"}}).
type APIError struct {
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration
	// Details is the raw error object (CONVERSATION_ADVANCED carries the
	// message that came in between).
	Details json.RawMessage
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("messora: %d %s: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("messora: %d %s", e.Status, e.Message)
}

// IsUnauthorized reports a 401: the key no longer works and the channel is
// "disconnected" (contract §8, no retry).
func IsUnauthorized(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusUnauthorized
}

// ErrorCode returns the Messora error code of err ("" when none).
func ErrorCode(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

// ---------------------------------------------------------------------------
// OAuth (contract §2).

// AuthorizeRequest is what the consent page needs.
type AuthorizeRequest struct {
	State            string
	CodeChallenge    string
	OrganizationID   string
	OrganizationName string
}

// AuthorizeURL is the consent page the browser is sent to.
func (c *Client) AuthorizeURL(in AuthorizeRequest) string {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", c.cfg.ClientID)
	q.Set("redirect_uri", c.cfg.RedirectURI)
	q.Set("state", in.State)
	q.Set("code_challenge", in.CodeChallenge)
	q.Set("code_challenge_method", "S256")
	q.Set("organization_id", in.OrganizationID)
	q.Set("organization_name", in.OrganizationName)
	return c.cfg.BaseURL + "/connect/clickfix?" + q.Encode()
}

// Grant is the answer of POST /connect/token.
type Grant struct {
	ConnectionID    string    `json:"connection_id"`
	APIKey          string    `json:"api_key"`
	APIBase         string    `json:"api_base"`
	Workspace       Workspace `json:"workspace"`
	OrganizationID  string    `json:"organization_id"`
	Scopes          []string  `json:"scopes"`
	SettingsVersion int64     `json:"settings_version"`
}

// Workspace is a Messora workspace.
type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ExchangeCode trades the callback's code for the connection key.
func (c *Client) ExchangeCode(ctx context.Context, code, verifier string) (Grant, error) {
	var g Grant
	err := c.do(ctx, http.MethodPost, c.cfg.BaseURL+"/api/v1/connect/token", "", "", map[string]string{
		"grant_type": "authorization_code", "code": code, "redirect_uri": c.cfg.RedirectURI,
		"client_id": c.cfg.ClientID, "client_secret": c.cfg.ClientSecret, "code_verifier": verifier,
	}, &g)
	if err != nil {
		return Grant{}, err
	}
	if g.ConnectionID == "" || g.APIKey == "" || g.APIBase == "" {
		return Grant{}, errors.New("messora: token answer is incomplete")
	}
	return g, nil
}

// Revoke ends a connection from ClickFix (with its own key).
func (c *Client) Revoke(ctx context.Context, apiKey, connectionID string) error {
	return c.do(ctx, http.MethodPost, c.cfg.BaseURL+"/api/v1/connect/revoke", apiKey, "", map[string]string{"connection_id": connectionID}, nil)
}

// ---------------------------------------------------------------------------
// Connection API (contract §4), on the grant's api_base.

// API is a connection-scoped client.
type API struct {
	c    *Client
	base string
	key  string
}

// API returns the client of one connection.
func (c *Client) API(apiBase, apiKey string) *API {
	return &API{c: c, base: strings.TrimRight(apiBase, "/"), key: apiKey}
}

// Connection is GET /connection (also the connection.updated payload).
type Connection struct {
	ConnectionID    string   `json:"connection_id"`
	Status          string   `json:"status"`
	SettingsVersion int64    `json:"settings_version"`
	Numbers         []Number `json:"numbers"`
}

// Number is a WhatsApp number open to the connection.
type Number struct {
	ID                 string `json:"id"`
	DisplayPhoneNumber string `json:"display_phone_number"`
	VerifiedName       string `json:"verified_name"`
	AIReplies          string `json:"ai_replies"`
	Automations        string `json:"automations"`
}

// Connection reads the connection's settings and numbers.
func (a *API) Connection(ctx context.Context) (Connection, error) {
	var out Connection
	err := a.c.do(ctx, http.MethodGet, a.base+"/connection", a.key, "", nil, &out)
	return out, err
}

// Activate switches the connection on after the signed test event.
func (a *API) Activate(ctx context.Context) error {
	return a.c.do(ctx, http.MethodPost, a.base+"/connection/activate", a.key, "", map[string]any{}, nil)
}

// Endpoint is a registered webhook endpoint with its signing secret.
type Endpoint struct {
	ID     string
	Secret string
}

// CreateWebhookEndpoint registers the connection's webhook URL; the
// signing secret is only in this answer.
func (a *API) CreateWebhookEndpoint(ctx context.Context, webhookURL, idempotencyKey string) (Endpoint, error) {
	var out struct {
		Endpoint struct {
			ID string `json:"id"`
		} `json:"endpoint"`
		Secret string `json:"secret"`
	}
	err := a.c.do(ctx, http.MethodPost, a.base+"/webhook-endpoints", a.key, idempotencyKey, map[string]any{
		"url": webhookURL, "description": "ClickFix", "event_types": EventTypes,
	}, &out)
	if err != nil {
		return Endpoint{}, err
	}
	if out.Endpoint.ID == "" || out.Secret == "" {
		return Endpoint{}, errors.New("messora: webhook endpoint answer is incomplete")
	}
	return Endpoint{ID: out.Endpoint.ID, Secret: out.Secret}, nil
}

// TestWebhookEndpoint asks Messora to send a signed webhook.test.
func (a *API) TestWebhookEndpoint(ctx context.Context, endpointID string) error {
	return a.c.do(ctx, http.MethodPost, a.base+"/webhook-endpoints/"+url.PathEscape(endpointID)+"/test", a.key, "", map[string]any{}, nil)
}

// do sends one JSON request. Answers wrapped in {"data": …} are unwrapped.
func (c *Client) do(ctx context.Context, method, u, key, idempotencyKey string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return parseError(resp, raw)
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &env) == nil && len(env.Data) > 0 && env.Data[0] == '{' {
		raw = env.Data
	}
	return json.Unmarshal(raw, out)
}

func parseError(resp *http.Response, raw []byte) error {
	e := &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
	var env struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &env) == nil && len(env.Error) > 0 {
		var body struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if env.Error[0] == '"' {
			// OAuth style: {"error":"invalid_grant","error_description":…}
			_ = json.Unmarshal(env.Error, &body.Code)
		} else {
			_ = json.Unmarshal(env.Error, &body)
			e.Details = env.Error
		}
		e.Code, e.Message = body.Code, firstNonEmpty(body.Message, e.Message)
	}
	if v := resp.Header.Get("Retry-After"); v != "" {
		if s, err := strconv.Atoi(v); err == nil {
			e.RetryAfter = time.Duration(s) * time.Second
		}
	}
	return e
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Webhooks (contract §5).

// SignatureHeader carries t=<unix>,v1=<hex>[,v1=<hex>].
const SignatureHeader = "Messora-Signature"

// Tolerance is the replay window.
const Tolerance = 5 * time.Minute

// Verify checks a Messora-Signature header against the raw body: HMAC-SHA256
// with the secret over "<t>.<body>", any v1 may match, t within five
// minutes of now.
func Verify(secret, header string, body []byte, now time.Time) error {
	if secret == "" || header == "" {
		return channels.ErrSignature
	}
	var ts int64
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			ts, _ = strconv.ParseInt(v, 10, 64)
		case "v1":
			sigs = append(sigs, v)
		}
	}
	if ts == 0 || len(sigs) == 0 {
		return channels.ErrSignature
	}
	at := time.Unix(ts, 0)
	if now.Sub(at) > Tolerance || at.Sub(now) > Tolerance {
		return channels.ErrSignature
	}
	want := Sign(secret, ts, body)
	for _, s := range sigs {
		if hmac.Equal([]byte(strings.ToLower(s)), []byte(want)) {
			return nil
		}
	}
	return channels.ErrSignature
}

// Sign computes the v1 value (tests and the fake use it).
func Sign(secret string, ts int64, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(ts, 10)))
	m.Write([]byte("."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// Envelope is one webhook delivery.
type Envelope struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Version   int             `json:"version"`
	CreatedAt time.Time       `json:"created_at"`
	Data      json.RawMessage `json:"data"`
}

// Revoked is the connection.revoked payload.
type Revoked struct {
	ConnectionID string `json:"connection_id"`
	Reason       string `json:"reason"`
}
