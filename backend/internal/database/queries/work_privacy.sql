-- TMS-82: privacy notices and who has read them.

-- name: CreateWorkPrivacyNotice :one
-- The caller holds LockWorkConfig, so two publications get two versions.
INSERT INTO work_privacy_notices (organization_id, audience, version, title, body, published_by)
SELECT sqlc.arg(organization_id)::bigint, sqlc.arg(audience)::text, COALESCE(max(n.version), 0) + 1,
       sqlc.arg(title)::text, sqlc.arg(body)::text, sqlc.narg(published_by)::bigint
FROM work_privacy_notices n
WHERE n.organization_id = sqlc.arg(organization_id)::bigint AND n.audience = sqlc.arg(audience)::text
RETURNING *;

-- name: CurrentWorkPrivacyNotice :one
SELECT * FROM work_privacy_notices
WHERE organization_id = sqlc.arg(organization_id) AND audience = sqlc.arg(audience)
ORDER BY version DESC LIMIT 1;

-- name: GetWorkPrivacyNotice :one
SELECT * FROM work_privacy_notices
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: ListWorkPrivacyNotices :many
SELECT n.*, c.read_count, c.unread_count
FROM work_privacy_notices n
CROSS JOIN LATERAL (
    SELECT count(p.read_at) AS read_count, count(*) - count(p.read_at) AS unread_count
    FROM work_privacy_people p WHERE p.organization_id = n.organization_id AND p.notice_id = n.id
) c
WHERE n.organization_id = sqlc.arg(organization_id) AND n.audience = sqlc.arg(audience)
ORDER BY n.version DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkPrivacyNotices :one
SELECT count(*) FROM work_privacy_notices
WHERE organization_id = sqlc.arg(organization_id) AND audience = sqlc.arg(audience);

-- name: CreateWorkPrivacyRead :execrows
-- The first reading counts; 0 rows when there is one.
INSERT INTO work_privacy_reads (organization_id, notice_id, user_id, contact_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(notice_id), sqlc.narg(user_id), sqlc.narg(contact_id))
ON CONFLICT DO NOTHING;

-- name: WorkPrivacyReadAt :one
SELECT read_at FROM work_privacy_reads
WHERE organization_id = sqlc.arg(organization_id) AND notice_id = sqlc.arg(notice_id)
  AND (user_id = sqlc.narg(user_id)::bigint OR contact_id = sqlc.narg(contact_id)::bigint);

-- name: ListWorkPrivacyPeople :many
-- Deleted users have no name or address here.
SELECT COALESCE(u.uuid, c.uuid)::uuid AS person_uuid,
       (CASE WHEN c.id IS NOT NULL THEN c.name WHEN u.deleted_at IS NULL THEN btrim(u.name || ' ' || u.surname) ELSE '' END)::text AS person_name,
       (CASE WHEN c.id IS NOT NULL THEN COALESCE(c.email, '') WHEN u.deleted_at IS NULL THEN u.email ELSE '' END)::text AS person_email,
       p.read_at
FROM work_privacy_people p
LEFT JOIN users u ON u.id = p.user_id
LEFT JOIN contacts c ON c.organization_id = p.organization_id AND c.id = p.contact_id
WHERE p.organization_id = sqlc.arg(organization_id) AND p.notice_id = sqlc.arg(notice_id)
  AND (p.read_at IS NOT NULL) = sqlc.arg(has_read)::boolean
ORDER BY p.read_at DESC, person_name, person_uuid
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkPrivacyPeople :one
SELECT count(*) FROM work_privacy_people
WHERE organization_id = sqlc.arg(organization_id) AND notice_id = sqlc.arg(notice_id)
  AND (read_at IS NOT NULL) = sqlc.arg(has_read)::boolean;

-- name: MoveWorkPrivacyReads :exec
-- Contact merge: the records follow to the surviving contact; when both read
-- a version, the earlier reading stays.
WITH moved AS (
    DELETE FROM work_privacy_reads d
    WHERE d.organization_id = sqlc.arg(organization_id) AND d.contact_id = sqlc.arg(from_id)::bigint
    RETURNING d.notice_id, d.read_at
)
INSERT INTO work_privacy_reads (organization_id, notice_id, contact_id, read_at)
SELECT sqlc.arg(organization_id), m.notice_id, sqlc.arg(into_id)::bigint, m.read_at FROM moved m
ON CONFLICT (organization_id, notice_id, contact_id)
DO UPDATE SET read_at = LEAST(work_privacy_reads.read_at, EXCLUDED.read_at);

-- name: ListWorkPrivacyReadsForExport :many
SELECT n.uuid AS notice_uuid, n.version, n.title, r.read_at
FROM work_privacy_reads r
JOIN work_privacy_notices n ON n.organization_id = r.organization_id AND n.id = r.notice_id
WHERE r.organization_id = sqlc.arg(organization_id) AND r.contact_id = sqlc.arg(contact_id)::bigint
ORDER BY r.read_at;
