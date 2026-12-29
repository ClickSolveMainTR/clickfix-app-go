DROP INDEX IF EXISTS idx_internal_messages_parent;
ALTER TABLE internal_messages DROP CONSTRAINT IF EXISTS internal_messages_parent_fkey;
ALTER TABLE internal_messages DROP CONSTRAINT IF EXISTS internal_messages_org_id_key;
ALTER TABLE internal_messages DROP COLUMN IF EXISTS parent_id;
