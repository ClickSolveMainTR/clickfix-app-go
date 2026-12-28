-- Reviews of work channels with two pairs of eyes (TMS-64). Open means
-- approved, not revoked and not expired, on the database clock. Channels of
-- private projects are never open to a review.

-- name: ListWorkChatReviewChannels :many
SELECT t.uuid, t.title,
       (CASE WHEN c.department_id IS NOT NULL THEN 'department' WHEN c.team_id IS NOT NULL THEN 'team' ELSE 'project' END)::text AS scope
FROM work_channels c
JOIN internal_threads t ON t.organization_id = c.organization_id AND t.id = c.thread_id AND t.kind = 'channel'
LEFT JOIN work_projects p ON p.organization_id = c.organization_id AND p.id = c.project_id
WHERE c.organization_id = sqlc.arg(organization_id) AND p.privacy IS DISTINCT FROM 'private'
  AND (sqlc.arg(q)::text = '' OR strpos(lower(t.title), lower(sqlc.arg(q)::text)) > 0)
ORDER BY lower(t.title), t.id
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkChatReviewChannels :one
SELECT COUNT(*)::bigint
FROM work_channels c
JOIN internal_threads t ON t.organization_id = c.organization_id AND t.id = c.thread_id AND t.kind = 'channel'
LEFT JOIN work_projects p ON p.organization_id = c.organization_id AND p.id = c.project_id
WHERE c.organization_id = sqlc.arg(organization_id) AND p.privacy IS DISTINCT FROM 'private'
  AND (sqlc.arg(q)::text = '' OR strpos(lower(t.title), lower(sqlc.arg(q)::text)) > 0);

-- name: WorkChatReviewerIDs :many
-- The active members who may ask for reviews and decide on them.
SELECT om.user_id
FROM organization_members om
JOIN organization_member_roles mr ON mr.organization_id = om.organization_id AND mr.member_id = om.id
JOIN role_permissions rp ON rp.role_id = mr.role_id
JOIN permissions p ON p.id = rp.permission_id AND p.slug IN ('tenant.work.access', 'tenant.work.chat_review')
JOIN users u ON u.id = om.user_id AND u.status = 'active' AND u.deleted_at IS NULL
WHERE om.organization_id = sqlc.arg(organization_id)
GROUP BY om.user_id
HAVING COUNT(DISTINCT p.slug) = 2
ORDER BY om.user_id;

-- name: CreateWorkChatReview :one
-- No row: no such channel, or one of a private project.
INSERT INTO work_chat_reviews (organization_id, thread_id, requested_by, reason, range_from, range_to, duration_hours)
SELECT c.organization_id, c.thread_id, sqlc.arg(requested_by), sqlc.arg(reason), sqlc.arg(range_from), sqlc.arg(range_to), sqlc.arg(duration_hours)
FROM work_channels c
JOIN internal_threads t ON t.organization_id = c.organization_id AND t.id = c.thread_id AND t.kind = 'channel'
LEFT JOIN work_projects p ON p.organization_id = c.organization_id AND p.id = c.project_id
WHERE c.organization_id = sqlc.arg(organization_id) AND t.uuid = sqlc.arg(channel_uuid) AND p.privacy IS DISTINCT FROM 'private'
RETURNING *;

-- name: ListWorkChatReviews :many
-- Newest first: the user's own, with others those of everybody else, with uuid
-- that one.
SELECT sqlc.embed(r), t.uuid AS channel_uuid, t.title AS channel_title,
       (CASE WHEN c.department_id IS NOT NULL THEN 'department' WHEN c.team_id IS NOT NULL THEN 'team' ELSE 'project' END)::text AS channel_scope,
       (p.privacy IS NOT DISTINCT FROM 'private')::boolean AS private,
       (r.status = 'approved' AND r.revoked_at IS NULL AND r.expires_at > now())::boolean AS open,
       u.uuid AS user_uuid, u.name AS user_name, u.surname AS user_surname,
       d.uuid AS decider_uuid, COALESCE(d.name, '')::text AS decider_name, COALESCE(d.surname, '')::text AS decider_surname
FROM work_chat_reviews r
JOIN work_channels c ON c.organization_id = r.organization_id AND c.thread_id = r.thread_id
JOIN internal_threads t ON t.organization_id = r.organization_id AND t.id = r.thread_id
LEFT JOIN work_projects p ON p.organization_id = c.organization_id AND p.id = c.project_id
JOIN users u ON u.id = r.requested_by
LEFT JOIN users d ON d.id = r.decided_by
WHERE r.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(uuid)::uuid IS NOT NULL OR (r.requested_by <> sqlc.arg(user_id)) = sqlc.arg(others)::boolean)
  AND (sqlc.narg(status)::text IS NULL OR r.status = sqlc.narg(status)::text)
  AND (sqlc.narg(uuid)::uuid IS NULL OR r.uuid = sqlc.narg(uuid)::uuid)
ORDER BY r.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkChatReviews :one
SELECT COUNT(*)::bigint FROM work_chat_reviews r
WHERE r.organization_id = sqlc.arg(organization_id)
  AND (r.requested_by <> sqlc.arg(user_id)) = sqlc.arg(others)::boolean
  AND (sqlc.narg(status)::text IS NULL OR r.status = sqlc.narg(status)::text);

-- name: DecideWorkChatReview :one
-- The access starts now. No row: somebody else decided first.
UPDATE work_chat_reviews
SET status = sqlc.arg(status), decided_at = now(), decided_by = sqlc.arg(decided_by)::bigint, decision_reason = sqlc.narg(decision_reason),
    expires_at = CASE WHEN sqlc.arg(status) = 'approved' THEN now() + make_interval(hours => duration_hours) END
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND status = 'pending'
RETURNING *;

-- name: RevokeWorkChatReview :one
-- No row: unknown, or not open.
UPDATE work_chat_reviews SET revoked_at = now(), revoked_by = sqlc.arg(revoked_by)::bigint
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid)
  AND status = 'approved' AND revoked_at IS NULL AND expires_at > now()
RETURNING *;

-- name: LockWorkChatReviewForReading :one
-- Whoever asked, and nobody else. A revocation waits until the read is
-- recorded, and a read after it finds the review closed.
SELECT r.thread_id, r.range_from, r.range_to, t.uuid AS channel_uuid,
       (r.status = 'approved' AND r.revoked_at IS NULL AND r.expires_at > clock_timestamp())::boolean AS open,
       (p.privacy IS NOT DISTINCT FROM 'private')::boolean AS private
FROM work_chat_reviews r
JOIN work_channels c ON c.organization_id = r.organization_id AND c.thread_id = r.thread_id
JOIN internal_threads t ON t.organization_id = r.organization_id AND t.id = r.thread_id AND t.kind = 'channel'
LEFT JOIN work_projects p ON p.organization_id = c.organization_id AND p.id = c.project_id
WHERE r.organization_id = sqlc.arg(organization_id) AND r.uuid = sqlc.arg(uuid) AND r.requested_by = sqlc.arg(user_id)
FOR SHARE OF r;

-- name: ListWorkChatReviewMessages :many
-- Oldest first, replies among the rest: the message they answer may be outside
-- the range. A deleted message has no text any more.
SELECT m.uuid, m.body, m.is_ai, m.created_at, m.edited_at, m.deleted_at, parent.uuid AS parent_uuid,
       u.uuid AS sender_uuid, u.name AS sender_name, u.surname AS sender_surname
FROM internal_messages m
JOIN users u ON u.id = m.sender_id
LEFT JOIN internal_messages parent ON parent.organization_id = m.organization_id AND parent.id = m.parent_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.thread_id = sqlc.arg(thread_id)
  AND m.created_at >= sqlc.arg(range_from) AND m.created_at < sqlc.arg(range_to)
ORDER BY m.id
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkChatReviewMessages :one
SELECT COUNT(*)::bigint FROM internal_messages m
WHERE m.organization_id = sqlc.arg(organization_id) AND m.thread_id = sqlc.arg(thread_id)
  AND m.created_at >= sqlc.arg(range_from) AND m.created_at < sqlc.arg(range_to);

-- name: WorkChatReviewHasMessage :one
SELECT EXISTS (
    SELECT 1 FROM internal_messages m
    WHERE m.organization_id = sqlc.arg(organization_id) AND m.thread_id = sqlc.arg(thread_id) AND m.uuid = sqlc.arg(uuid)
      AND m.created_at >= sqlc.arg(range_from) AND m.created_at < sqlc.arg(range_to) AND m.deleted_at IS NULL
)::boolean;

-- name: WorkChatReviewNotice :one
-- What the notifications about it say.
SELECT r.status, r.requested_by, r.expires_at, o.timezone, t.title AS channel_title,
       (p.privacy IS NOT DISTINCT FROM 'private')::boolean AS private,
       TRIM(u.name || ' ' || u.surname)::text AS user_name
FROM work_chat_reviews r
JOIN work_channels c ON c.organization_id = r.organization_id AND c.thread_id = r.thread_id
JOIN internal_threads t ON t.organization_id = r.organization_id AND t.id = r.thread_id
LEFT JOIN work_projects p ON p.organization_id = c.organization_id AND p.id = c.project_id
JOIN organizations o ON o.id = r.organization_id
JOIN users u ON u.id = r.requested_by
WHERE r.organization_id = sqlc.arg(organization_id) AND r.uuid = sqlc.arg(uuid);
