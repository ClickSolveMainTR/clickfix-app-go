-- Data-loss note: drops work_channels, work_channel_reads, all channel threads/messages,
-- and edited_at/deleted_at columns on internal_messages.

DROP TABLE IF EXISTS work_channel_reads;
DROP TABLE IF EXISTS work_channels;

DELETE FROM internal_threads WHERE kind = 'channel';

ALTER TABLE internal_threads DROP CONSTRAINT IF EXISTS internal_threads_kind_check;
ALTER TABLE internal_threads
    ADD CONSTRAINT internal_threads_kind_check CHECK (kind IN ('direct', 'group', 'swarm'));

DELETE FROM internal_messages WHERE deleted_at IS NOT NULL;
ALTER TABLE internal_messages DROP CONSTRAINT IF EXISTS internal_messages_body_check;
ALTER TABLE internal_messages
    ADD CONSTRAINT internal_messages_body_check CHECK (length(trim(body)) BETWEEN 1 AND 8000);

DROP INDEX IF EXISTS idx_internal_messages_thread_active;
ALTER TABLE internal_messages
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS edited_at;
