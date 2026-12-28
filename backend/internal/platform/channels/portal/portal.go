// Package portal is the channel of the support portal (TMS-47). Customers
// write there signed in, not through a webhook, and read the replies from the
// conversation itself: a reply is delivered as soon as it is marked as sent.
package portal

import (
	"context"
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
)

var errNoWebhook = errors.New("the portal has no webhook")

// Adapter is the portal channel. An organization has one instance, opened
// with the first request; nobody connects it.
type Adapter struct{}

// New builds the adapter.
func New() *Adapter { return &Adapter{} }

// Type implements channels.Adapter.
func (*Adapter) Type() string { return channels.TypePortal }

// Capabilities implements channels.Adapter.
func (*Adapter) Capabilities() channels.Capabilities {
	return channels.Capabilities{Media: true, Threading: true}
}

// Fields implements channels.Adapter.
func (*Adapter) Fields() []channels.Field { return nil }

// Connect implements channels.Adapter.
func (*Adapter) Connect(_ context.Context, inst channels.Instance) (string, error) {
	return inst.ExternalID, nil
}

// VerifyWebhook implements channels.Adapter.
func (*Adapter) VerifyWebhook(*http.Request, []byte, channels.Instance) error { return errNoWebhook }

// ParseWebhook implements channels.Adapter.
func (*Adapter) ParseWebhook(context.Context, *http.Request, []byte, channels.Instance) (channels.WebhookResult, error) {
	return channels.WebhookResult{}, errNoWebhook
}

// Send implements channels.Adapter.
func (*Adapter) Send(_ context.Context, _ channels.Instance, msg channels.OutboundMessage) (channels.SendResult, error) {
	return channels.SendResult{ExternalID: msg.MessageUUID.String()}, nil
}

// EditMessage implements channels.MessageEditor: the portal shows the message
// as it is now.
func (*Adapter) EditMessage(context.Context, channels.Instance, channels.MessageEdit) error {
	return nil
}

var (
	_ channels.Adapter       = (*Adapter)(nil)
	_ channels.MessageEditor = (*Adapter)(nil)
)
