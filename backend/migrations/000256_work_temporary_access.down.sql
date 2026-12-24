-- Data-loss note: temporary access is removed; without its window it would
-- become permanent.
DELETE FROM work_relation_tuples WHERE expires_at IS NOT NULL;
DELETE FROM work_project_members WHERE expires_at IS NOT NULL;
-- The version triggers are deferred; run them now, a table with pending
-- trigger events cannot be altered.
SET CONSTRAINTS ALL IMMEDIATE;

DROP INDEX IF EXISTS idx_work_project_members_expiry;
ALTER TABLE work_project_members
    DROP CONSTRAINT IF EXISTS chk_work_project_members_window,
    DROP COLUMN IF EXISTS starts_at,
    DROP COLUMN IF EXISTS expires_at;
DROP INDEX IF EXISTS idx_work_relation_tuples_expiry;
ALTER TABLE work_relation_tuples
    DROP CONSTRAINT IF EXISTS chk_work_relation_tuples_window,
    DROP COLUMN IF EXISTS starts_at,
    DROP COLUMN IF EXISTS expires_at;
