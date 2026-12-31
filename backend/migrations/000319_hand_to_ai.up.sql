-- Giving a conversation back to the AI (MCF-15).
-- owner_rule: the AI's silence follows conversations.owner_type instead of
-- the old rule. Off for everybody; an operator turns it on for one
-- organization after the owner backfill (cmd/backfill-conversation-owners).
ALTER TABLE ai_agent_configs ADD COLUMN owner_rule BOOLEAN NOT NULL DEFAULT FALSE;

-- The earlier job of a message that is answered again: ai_agent_jobs allows
-- one job per message and task, and stays as it is. Neither result nor reason
-- is kept, so there is nothing of the customer to erase here.
CREATE TABLE ai_agent_job_archive (
    id              BIGSERIAL   PRIMARY KEY,
    job_uuid        UUID        NOT NULL,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    conversation_id BIGINT      NOT NULL,
    message_id      BIGINT      NOT NULL,
    task            TEXT        NOT NULL,
    status          TEXT        NOT NULL,
    run_uuid        UUID        NULL REFERENCES ai_runs (uuid) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL,
    archived_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (organization_id, conversation_id) REFERENCES conversations (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_ai_agent_job_archive_conversation ON ai_agent_job_archive (organization_id, conversation_id, id DESC);

INSERT INTO permissions (name, slug) VALUES
    ('Give conversations to the AI', 'tenant.conversations.hand_to_ai')
ON CONFLICT (slug) DO NOTHING;

-- The built-in roles that may assign a conversation.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN role_permissions have ON have.role_id = r.id
JOIN permissions assign ON assign.id = have.permission_id AND assign.slug = 'tenant.conversations.assign'
CROSS JOIN permissions p
WHERE r.scope = 'tenant' AND r.organization_id IS NULL AND p.slug = 'tenant.conversations.hand_to_ai'
ON CONFLICT DO NOTHING;
