-- Break-glass access of work management (TMS-13). Open means not revoked and
-- not expired, on the database clock.

-- name: WorkLockMemberForBreakGlass :one
-- Puts two requests of the same person in order. No row: not a member.
SELECT user_id FROM organization_members
WHERE organization_id = sqlc.arg(organization_id) AND user_id = sqlc.arg(user_id)
FOR NO KEY UPDATE;

-- name: WorkBreakGlassOpen :one
SELECT EXISTS (
    SELECT 1 FROM work_break_glass b
    WHERE b.organization_id = sqlc.arg(organization_id) AND b.user_id = sqlc.arg(user_id)
      AND b.revoked_at IS NULL AND b.expires_at > now()
)::boolean;

-- name: StartWorkBreakGlass :one
INSERT INTO work_break_glass (organization_id, user_id, reason, expires_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(user_id), sqlc.arg(reason), now() + make_interval(mins => sqlc.arg(minutes)::int))
RETURNING *;

-- name: RevokeWorkBreakGlass :one
-- user_id limits it to the person's own access. No row: unknown, or ended.
UPDATE work_break_glass b SET revoked_at = now(), revoked_by = sqlc.arg(revoked_by)::bigint
WHERE b.organization_id = sqlc.arg(organization_id) AND b.uuid = sqlc.arg(uuid)
  AND (sqlc.narg(user_id)::bigint IS NULL OR b.user_id = sqlc.narg(user_id)::bigint)
  AND b.revoked_at IS NULL AND b.expires_at > now()
RETURNING b.*;

-- name: ListWorkBreakGlass :many
-- Newest first; user_id and uuid narrow the list.
SELECT b.uuid, b.reason, b.starts_at, b.expires_at, b.revoked_at,
       (CASE WHEN b.revoked_at IS NOT NULL THEN 'revoked' WHEN b.expires_at <= now() THEN 'expired' ELSE 'active' END)::text AS status,
       u.uuid AS user_uuid, u.name AS user_name, u.surname AS user_surname,
       r.uuid AS revoker_uuid, COALESCE(r.name, '')::text AS revoker_name, COALESCE(r.surname, '')::text AS revoker_surname
FROM work_break_glass b
JOIN users u ON u.id = b.user_id
LEFT JOIN users r ON r.id = b.revoked_by
WHERE b.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(user_id)::bigint IS NULL OR b.user_id = sqlc.narg(user_id)::bigint)
  AND (sqlc.narg(uuid)::uuid IS NULL OR b.uuid = sqlc.narg(uuid)::uuid)
ORDER BY b.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkBreakGlass :one
SELECT COUNT(*)::bigint FROM work_break_glass b
WHERE b.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(user_id)::bigint IS NULL OR b.user_id = sqlc.narg(user_id)::bigint);

-- name: WorkExpireBreakGlass :many
-- Platform-wide worker: marks what has expired, so it is reported once.
WITH due AS (
    SELECT id FROM work_break_glass
    WHERE revoked_at IS NULL AND expiry_recorded_at IS NULL AND expires_at <= now()
    ORDER BY id LIMIT sqlc.arg(limit_count) FOR UPDATE SKIP LOCKED
)
UPDATE work_break_glass b SET expiry_recorded_at = now()
FROM due, users u
WHERE b.id = due.id AND u.id = b.user_id
RETURNING b.id, b.organization_id, b.uuid, b.expires_at, u.uuid AS user_uuid;

-- name: WorkBreakGlassNotice :one
-- What the notification about it says.
SELECT b.user_id, b.reason, b.expires_at, o.timezone,
       TRIM(u.name || ' ' || u.surname)::text AS user_name
FROM work_break_glass b
JOIN organizations o ON o.id = b.organization_id
JOIN users u ON u.id = b.user_id
WHERE b.organization_id = sqlc.arg(organization_id) AND b.uuid = sqlc.arg(uuid);

-- name: WorkAdminUserIDs :many
-- The active members with tenant.work.admin.
SELECT DISTINCT om.user_id
FROM organization_members om
JOIN organization_member_roles mr ON mr.organization_id = om.organization_id AND mr.member_id = om.id
JOIN role_permissions rp ON rp.role_id = mr.role_id
JOIN permissions p ON p.id = rp.permission_id AND p.slug = 'tenant.work.admin'
JOIN users u ON u.id = om.user_id AND u.status = 'active' AND u.deleted_at IS NULL
WHERE om.organization_id = sqlc.arg(organization_id)
ORDER BY om.user_id;
