-- Data-loss note: the recorded owners are dropped.
ALTER TABLE conversations
    DROP COLUMN owner_changed_by,
    DROP COLUMN owner_changed_at,
    DROP COLUMN owner_type;
