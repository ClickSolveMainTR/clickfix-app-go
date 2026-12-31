-- MCF-2: Messora channel (WhatsApp through Messora, contract v1 draft 2).
-- A connection links one Messora workspace to one ClickFix organization. Its
-- channel instance (channel_instances, type 'messora') holds the sealed API
-- key and webhook secret; the instance uuid is the webhook path
-- /v1/webhooks/channels/messora/{uuid}.

CREATE TABLE messora_connections (
    id                  BIGSERIAL    PRIMARY KEY,
    uuid                UUID         NOT NULL,
    organization_id     BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    channel_instance_id BIGINT       NOT NULL REFERENCES channel_instances (id) ON DELETE CASCADE,
    -- Messora's ids (contract §2).
    connection_id       UUID         NOT NULL,
    workspace_id        UUID         NOT NULL,
    workspace_name      TEXT         NOT NULL DEFAULT '',
    api_base            TEXT         NOT NULL,
    scopes              TEXT[]       NOT NULL DEFAULT '{}',
    -- pending: waiting for the signed webhook.test, then activate (30 min).
    status              TEXT         NOT NULL DEFAULT 'pending',
    settings_version    BIGINT       NOT NULL DEFAULT 0,
    webhook_endpoint_id UUID         NULL,
    -- Why it ended: disconnected | uninstalled | replaced | plan (Messora's
    -- connection.revoked reasons), unauthorized (401), revoked (from
    -- ClickFix), expired (never activated).
    disconnect_reason   TEXT         NOT NULL DEFAULT '',
    terms_accepted_at   TIMESTAMPTZ  NOT NULL,
    activated_at        TIMESTAMPTZ  NULL,
    disconnected_at     TIMESTAMPTZ  NULL,
    settings_checked_at TIMESTAMPTZ  NULL,
    created_by          BIGINT       NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT messora_connections_uuid_uq UNIQUE (uuid),
    CONSTRAINT messora_connections_instance_uq UNIQUE (channel_instance_id),
    CONSTRAINT messora_connections_connection_uq UNIQUE (connection_id),
    CONSTRAINT messora_connections_status_chk CHECK (status IN ('pending', 'active', 'disconnected'))
);

-- One active connection per workspace and organization: a reconnect stays
-- pending beside the old one and replaces it when it activates.
CREATE UNIQUE INDEX uq_messora_connections_active_workspace
    ON messora_connections (organization_id, workspace_id) WHERE status = 'active';
CREATE INDEX idx_messora_connections_org ON messora_connections (organization_id, status);

CREATE TRIGGER trg_messora_connections_set_updated_at
    BEFORE UPDATE ON messora_connections FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- The numbers a connection opens (GET /connection). A number is open to at
-- most one active connection in all of ClickFix.
CREATE TABLE messora_numbers (
    id                   BIGSERIAL    PRIMARY KEY,
    connection_id        BIGINT       NOT NULL REFERENCES messora_connections (id) ON DELETE CASCADE,
    organization_id      BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    phone_number_id      UUID         NOT NULL,
    display_phone_number TEXT         NOT NULL DEFAULT '',
    verified_name        TEXT         NOT NULL DEFAULT '',
    ai_replies           TEXT         NOT NULL DEFAULT 'messora',
    automations          TEXT         NOT NULL DEFAULT 'messora',
    active               BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT messora_numbers_connection_number_uq UNIQUE (connection_id, phone_number_id),
    CONSTRAINT messora_numbers_ai_chk CHECK (ai_replies IN ('messora', 'clickfix', 'off')),
    CONSTRAINT messora_numbers_automations_chk CHECK (automations IN ('messora', 'clickfix', 'off'))
);

CREATE UNIQUE INDEX uq_messora_numbers_active ON messora_numbers (phone_number_id) WHERE active;

CREATE TRIGGER trg_messora_numbers_set_updated_at
    BEFORE UPDATE ON messora_numbers FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- OAuth state (contract §2 step 1): random, single use, bound to the member
-- and organization that started it. Only its hash is stored; the PKCE
-- verifier is derived from the state with the server key.
CREATE TABLE messora_oauth_states (
    state_hash        BYTEA        PRIMARY KEY,
    organization_id   BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    user_id           BIGINT       NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    terms_accepted_at TIMESTAMPTZ  NOT NULL,
    expires_at        TIMESTAMPTZ  NOT NULL,
    used_at           TIMESTAMPTZ  NULL,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_messora_oauth_states_expires ON messora_oauth_states (expires_at);

-- Webhook event ids already handled (contract §5: at least once, unordered).
CREATE TABLE messora_webhook_events (
    event_id      UUID         PRIMARY KEY,
    connection_id BIGINT       NOT NULL REFERENCES messora_connections (id) ON DELETE CASCADE,
    event_type    TEXT         NOT NULL,
    received_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_messora_webhook_events_received ON messora_webhook_events (received_at);
