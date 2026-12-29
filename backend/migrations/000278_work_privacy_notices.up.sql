-- TMS-82: privacy notices of an organization and who has read them.
--
-- Reading is not consent; consents are in contact_consents.

-- A published version never changes: a correction is a new version, which
-- everybody is asked to read again.
CREATE TABLE work_privacy_notices (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    audience        TEXT        NOT NULL CHECK (audience IN ('employee', 'customer')),
    version         INT         NOT NULL CHECK (version > 0),
    title           TEXT        NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
    -- Markdown.
    body            TEXT        NOT NULL CHECK (char_length(btrim(body)) BETWEEN 1 AND 50000),
    published_by    BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    published_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_privacy_notices_org_id UNIQUE (organization_id, id),
    CONSTRAINT uq_work_privacy_notices_version UNIQUE (organization_id, audience, version)
);

-- The record outlives the membership and the portal account: it refers to the
-- user and the contact, which stay when they are anonymized.
CREATE TABLE work_privacy_reads (
    id              BIGSERIAL   PRIMARY KEY,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    notice_id       BIGINT      NOT NULL,
    user_id         BIGINT      NULL REFERENCES users (id) ON DELETE CASCADE,
    contact_id      BIGINT      NULL,
    read_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_work_privacy_reads_person CHECK (num_nonnulls(user_id, contact_id) = 1),
    CONSTRAINT uq_work_privacy_reads_user UNIQUE (organization_id, notice_id, user_id),
    CONSTRAINT uq_work_privacy_reads_contact UNIQUE (organization_id, notice_id, contact_id),
    CONSTRAINT fk_work_privacy_reads_notice FOREIGN KEY (organization_id, notice_id)
        REFERENCES work_privacy_notices (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_privacy_reads_contact FOREIGN KEY (organization_id, contact_id)
        REFERENCES contacts (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_privacy_reads_user ON work_privacy_reads (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX idx_work_privacy_reads_contact ON work_privacy_reads (organization_id, contact_id) WHERE contact_id IS NOT NULL;

-- Who has read a notice, and for the current version also who still has to:
-- members who may open the work module, and customers who may sign in to the
-- portal. read_at is NULL for the latter.
CREATE VIEW work_privacy_people AS
SELECT r.organization_id, r.notice_id, r.user_id, r.contact_id, r.read_at
FROM work_privacy_reads r
UNION ALL
SELECT n.organization_id, n.id, om.user_id, NULL::bigint, NULL::timestamptz
FROM work_privacy_notices n
JOIN organization_members om ON om.organization_id = n.organization_id
JOIN users u ON u.id = om.user_id AND u.status = 'active' AND u.deleted_at IS NULL
WHERE n.audience = 'employee'
  AND NOT EXISTS (SELECT 1 FROM work_privacy_notices l WHERE l.organization_id = n.organization_id AND l.audience = n.audience AND l.version > n.version)
  AND NOT EXISTS (SELECT 1 FROM work_privacy_reads r WHERE r.organization_id = n.organization_id AND r.notice_id = n.id AND r.user_id = om.user_id)
  AND EXISTS (
    SELECT 1 FROM organization_member_roles mr
    JOIN role_permissions rp ON rp.role_id = mr.role_id
    JOIN permissions p ON p.id = rp.permission_id AND p.slug = 'tenant.work.access'
    WHERE mr.organization_id = om.organization_id AND mr.member_id = om.id)
UNION ALL
SELECT n.organization_id, n.id, NULL::bigint, a.contact_id, NULL::timestamptz
FROM work_privacy_notices n
JOIN work_portal_accounts a ON a.organization_id = n.organization_id AND a.status = 'active'
JOIN contacts c ON c.organization_id = a.organization_id AND c.id = a.contact_id AND NOT c.blocked AND c.deleted_at IS NULL
WHERE n.audience = 'customer'
  AND NOT EXISTS (SELECT 1 FROM work_privacy_notices l WHERE l.organization_id = n.organization_id AND l.audience = n.audience AND l.version > n.version)
  AND NOT EXISTS (SELECT 1 FROM work_privacy_reads r WHERE r.organization_id = n.organization_id AND r.notice_id = n.id AND r.contact_id = a.contact_id);
