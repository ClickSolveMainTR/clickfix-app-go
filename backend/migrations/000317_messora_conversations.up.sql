-- MCF-3: state Messora keeps per conversation and contact that ClickFix
-- needs before it replies: automatic replies paused (contract v1 §6) and
-- the contact's opt-out. Messora events arrive out of order, so each value
-- keeps the time it changed and only a newer event moves it.
CREATE TABLE messora_conversations (
    connection_id      BIGINT       NOT NULL REFERENCES messora_connections (id) ON DELETE CASCADE,
    conversation_id    UUID         NOT NULL,
    organization_id    BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    phone_number_id    UUID         NOT NULL,
    contact_id         UUID         NULL,
    paused             BOOLEAN      NOT NULL DEFAULT FALSE,
    paused_changed_at  TIMESTAMPTZ  NULL,
    created_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (connection_id, conversation_id)
);

CREATE INDEX messora_conversations_org_idx ON messora_conversations (organization_id);

CREATE TABLE messora_contacts (
    connection_id      BIGINT       NOT NULL REFERENCES messora_connections (id) ON DELETE CASCADE,
    contact_id         UUID         NOT NULL,
    organization_id    BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    opted_out          BOOLEAN      NOT NULL DEFAULT FALSE,
    opted_changed_at   TIMESTAMPTZ  NULL,
    updated_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (connection_id, contact_id)
);

CREATE INDEX messora_contacts_org_idx ON messora_contacts (organization_id);
