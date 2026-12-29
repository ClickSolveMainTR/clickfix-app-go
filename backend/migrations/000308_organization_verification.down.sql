-- Data-loss note: drops the verification marks of all organizations.
ALTER TABLE organizations
    DROP COLUMN IF EXISTS verified_by_user_id,
    DROP COLUMN IF EXISTS verified_at;
