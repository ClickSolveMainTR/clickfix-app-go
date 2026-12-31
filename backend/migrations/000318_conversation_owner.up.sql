-- Conversation ownership (MCF-13): who answers a conversation, nobody yet, a
-- person or the AI. Nothing reads or writes it yet; the transitions are
-- aiagents/ownership.Next. The default is a constant, so existing rows are
-- not rewritten.
ALTER TABLE conversations
    ADD COLUMN owner_type       TEXT        NOT NULL DEFAULT 'none',
    -- NULL until the owner is written for the first time.
    ADD COLUMN owner_changed_at TIMESTAMPTZ NULL,
    -- The teammate who changed it; NULL for the system and the AI.
    ADD COLUMN owner_changed_by BIGINT      NULL;
ALTER TABLE conversations
    ADD CONSTRAINT chk_conversations_owner_type CHECK (owner_type IN ('none', 'human', 'ai')),
    ADD CONSTRAINT fk_conversations_owner_changed_by FOREIGN KEY (owner_changed_by) REFERENCES users (id) ON DELETE SET NULL;
