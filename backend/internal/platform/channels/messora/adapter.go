package messora

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
)

// ErrUseConnectFlow: a Messora channel is only made by the OAuth flow
// (POST /v1/tenant/channels/messora/connect), never from the generic form.
var ErrUseConnectFlow = errors.New("messora: connect with the Messora button")

// Adapter is the Messora channel type. Its webhook route is the module's
// own (/v1/webhooks/channels/messora/{uuid}); the adapter verifies
// signatures and sends.
type Adapter struct {
	Client *Client
	// Lookup reads the connection and conversation state a send needs; nil
	// until the messora module is wired (sends then fail permanently).
	Lookup Lookup
	now    func() time.Time
}

// NewAdapter builds the adapter.
func NewAdapter(c *Client) *Adapter { return &Adapter{Client: c, now: time.Now} }

// WithLookup sets what Send and NotifyStatus read from ClickFix (the
// messora module).
func (a *Adapter) WithLookup(l Lookup) *Adapter { a.Lookup = l; return a }

// Type implements channels.Adapter.
func (a *Adapter) Type() string { return Type }

// Capabilities implements channels.Adapter.
func (a *Adapter) Capabilities() channels.Capabilities {
	return channels.Capabilities{
		Media: true, Templates: true, Reactions: true, DeliveryReceipts: true, ReadReceipts: true,
		ReplyWindow: 24 * time.Hour, MaxTextLength: 4096,
	}
}

// Fields implements channels.Adapter. Both are set by the connect flow.
func (a *Adapter) Fields() []channels.Field {
	return []channels.Field{
		{Key: FieldAPIKey, LabelKey: "channels.messora.api_key", Secret: true, Required: true},
		{Key: FieldWebhookSecret, LabelKey: "channels.messora.webhook_secret", Secret: true, Required: true},
	}
}

// Connect implements channels.Adapter: the generic form cannot make one.
func (a *Adapter) Connect(context.Context, channels.Instance) (string, error) {
	return "", ErrUseConnectFlow
}

// CheckHealth implements channels.HealthChecker. The messora module owns
// the connection's state (settings refresh, revoked events, 401 answers),
// so the generic sweep never marks a Messora channel failing on its own.
func (a *Adapter) CheckHealth(context.Context, channels.Instance) (channels.Health, error) {
	return channels.Health{OK: true}, nil
}

// VerifyWebhook implements channels.Adapter.
func (a *Adapter) VerifyWebhook(r *http.Request, body []byte, inst channels.Instance) error {
	return Verify(inst.Credentials[FieldWebhookSecret], r.Header.Get(SignatureHeader), body, a.now())
}

// ParseWebhook implements channels.Adapter. Messora events are handled by
// the messora module (they carry connection and conversation state, not
// only messages).
func (a *Adapter) ParseWebhook(context.Context, *http.Request, []byte, channels.Instance) (channels.WebhookResult, error) {
	return channels.WebhookResult{}, nil
}
