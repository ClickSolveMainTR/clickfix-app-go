-- CF-175: monthly sending limit per WhatsApp number (decisions of 31 Dec,
-- issue #35). Every outgoing WhatsApp message counts against the number it
-- was sent from, replies inside the 24-hour window included. When the number
-- is full only business-initiated messages (outside the window) stop; inbound
-- messages are never blocked. The limit comes from plans and overrides, which
-- the platform admin edits: the catalog default is unlimited, so nothing
-- changes until a value is set. The check runs only when the backend flag
-- CHANNELS_WHATSAPP_LIMIT is on.
INSERT INTO billing_features(key, kind, label_tr, label_en, unit, aggregation, period, default_unlimited) VALUES
    ('whatsapp.messages_per_number', 'limit', 'Numara başına aylık WhatsApp mesajı', 'WhatsApp messages per number per month', 'message', 'none', 'month', true)
ON CONFLICT (key) DO NOTHING;

-- One row per number and calendar month (Turkey time). used counts messages
-- the provider accepted; reserved counts messages being sent right now, so
-- concurrent sends cannot pass the limit. A new month starts at zero.
CREATE TABLE whatsapp_send_counts (
    organization_id     BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    channel_instance_id BIGINT      NOT NULL REFERENCES channel_instances (id) ON DELETE CASCADE,
    period_start        DATE        NOT NULL,
    used                INTEGER     NOT NULL DEFAULT 0 CHECK (used >= 0),
    reserved            INTEGER     NOT NULL DEFAULT 0 CHECK (reserved >= 0),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (channel_instance_id, period_start)
);

CREATE INDEX idx_whatsapp_send_counts_org ON whatsapp_send_counts (organization_id, period_start);

-- One row per outgoing message: reserved before the send, counted once the
-- provider accepted it, released when it failed or Meta rejected it later.
-- The state change is what makes a retried send or a repeated webhook count
-- only once.
CREATE TABLE whatsapp_send_reservations (
    message_id          BIGINT      PRIMARY KEY REFERENCES messages (id) ON DELETE CASCADE,
    organization_id     BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    channel_instance_id BIGINT      NOT NULL,
    period_start        DATE        NOT NULL,
    state               TEXT        NOT NULL CHECK (state IN ('reserved', 'counted', 'released')),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (channel_instance_id, period_start) REFERENCES whatsapp_send_counts (channel_instance_id, period_start) ON DELETE CASCADE
);
