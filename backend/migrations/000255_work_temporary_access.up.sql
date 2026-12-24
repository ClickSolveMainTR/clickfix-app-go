-- TMS-12: temporary access. A role or project membership with a window counts
-- only from starts_at until expires_at; both NULL means permanent. Queries
-- compare with now(), so access ends on time; a scheduled job removes what has
-- expired.
ALTER TABLE work_relation_tuples
    ADD COLUMN starts_at  TIMESTAMPTZ NULL,
    ADD COLUMN expires_at TIMESTAMPTZ NULL,
    ADD CONSTRAINT chk_work_relation_tuples_window CHECK (
        (starts_at IS NULL AND expires_at IS NULL)
        OR (starts_at IS NOT NULL AND expires_at IS NOT NULL AND relation <> 'parent'
            AND expires_at > starts_at AND expires_at - starts_at <= INTERVAL '30 days'));
CREATE INDEX idx_work_relation_tuples_expiry ON work_relation_tuples (organization_id, expires_at)
    WHERE expires_at IS NOT NULL;

ALTER TABLE work_project_members
    ADD COLUMN starts_at  TIMESTAMPTZ NULL,
    ADD COLUMN expires_at TIMESTAMPTZ NULL,
    ADD CONSTRAINT chk_work_project_members_window CHECK (
        (starts_at IS NULL AND expires_at IS NULL)
        OR (starts_at IS NOT NULL AND expires_at IS NOT NULL
            AND expires_at > starts_at AND expires_at - starts_at <= INTERVAL '30 days'));
CREATE INDEX idx_work_project_members_expiry ON work_project_members (expires_at)
    WHERE expires_at IS NOT NULL;
