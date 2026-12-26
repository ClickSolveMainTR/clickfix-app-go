-- Replies to a chat message (TMS-40). One level: a reply has no replies.
ALTER TABLE internal_messages ADD COLUMN parent_id BIGINT NULL;
ALTER TABLE internal_messages ADD CONSTRAINT internal_messages_org_id_key UNIQUE (organization_id, id);
ALTER TABLE internal_messages ADD CONSTRAINT internal_messages_parent_fkey
    FOREIGN KEY (organization_id, parent_id) REFERENCES internal_messages (organization_id, id) ON DELETE CASCADE;
CREATE INDEX idx_internal_messages_parent ON internal_messages (organization_id, parent_id, id)
    WHERE parent_id IS NOT NULL;
