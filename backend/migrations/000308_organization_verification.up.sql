-- CF-276: a platform admin marks an organization as a verified business.
-- verified_at is the moment of verification and verified_by_user_id the
-- platform user who did it; NULL means not verified. This is separate from
-- status: a new (active) organization is not verified, and existing ones
-- start unverified too. The remote support badge reads verified_at.
ALTER TABLE organizations
    ADD COLUMN verified_at TIMESTAMPTZ NULL,
    ADD COLUMN verified_by_user_id BIGINT NULL REFERENCES users(id) ON DELETE SET NULL;
