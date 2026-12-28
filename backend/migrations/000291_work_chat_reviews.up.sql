-- TMS-64: reading a work channel one is not in, for an investigation. One
-- person with tenant.work.chat_review asks, a different one approves, and the
-- first reads the messages of a fixed range for a few hours. Every read is in
-- work_audit_events. Only work channels: direct and group chats have no row in
-- work_channels.
CREATE TABLE work_chat_reviews (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    thread_id       BIGINT      NOT NULL,
    requested_by    BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    reason          TEXT        NOT NULL,
    -- The messages it covers: range_from <= created_at < range_to.
    range_from      TIMESTAMPTZ NOT NULL,
    range_to        TIMESTAMPTZ NOT NULL,
    duration_hours  INT         NOT NULL,
    status          TEXT        NOT NULL DEFAULT 'pending',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at      TIMESTAMPTZ NULL,
    decided_by      BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    decision_reason TEXT        NULL,
    expires_at      TIMESTAMPTZ NULL,
    revoked_at      TIMESTAMPTZ NULL,
    revoked_by      BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT fk_work_chat_reviews_channel FOREIGN KEY (organization_id, thread_id)
        REFERENCES work_channels (organization_id, thread_id) ON DELETE CASCADE,
    CONSTRAINT chk_work_chat_reviews_reason CHECK (char_length(reason) BETWEEN 10 AND 500),
    CONSTRAINT chk_work_chat_reviews_decision_reason CHECK (char_length(decision_reason) BETWEEN 1 AND 500),
    CONSTRAINT chk_work_chat_reviews_range CHECK (range_from < range_to AND range_to <= created_at AND range_to - range_from <= INTERVAL '90 days'),
    CONSTRAINT chk_work_chat_reviews_duration CHECK (duration_hours BETWEEN 1 AND 72),
    CONSTRAINT chk_work_chat_reviews_status CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    CONSTRAINT chk_work_chat_reviews_decided CHECK ((status = 'pending') = (decided_at IS NULL)),
    CONSTRAINT chk_work_chat_reviews_access CHECK ((status = 'approved') = (expires_at IS NOT NULL) AND (revoked_at IS NULL OR status = 'approved')),
    -- Four eyes. decided_by is NULL only after that account was deleted.
    CONSTRAINT chk_work_chat_reviews_four_eyes CHECK (status NOT IN ('approved', 'rejected') OR decided_by <> requested_by)
);
CREATE INDEX idx_work_chat_reviews_organization ON work_chat_reviews (organization_id, id DESC);
CREATE INDEX idx_work_chat_reviews_thread ON work_chat_reviews (organization_id, thread_id);
CREATE UNIQUE INDEX uq_work_chat_reviews_pending ON work_chat_reviews (organization_id, requested_by, thread_id) WHERE status = 'pending';

INSERT INTO permissions (name, slug) VALUES
    ('Review work management channels', 'tenant.work.chat_review')
ON CONFLICT (slug) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.scope = 'tenant'
  AND r.organization_id IS NULL
  AND r.slug IN ('owner', 'admin')
  AND p.slug = 'tenant.work.chat_review'
ON CONFLICT DO NOTHING;
