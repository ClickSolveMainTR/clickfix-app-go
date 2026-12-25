-- Comments on tasks (TMS-24).

-- name: ListWorkComments :many
-- Newest first. With id only that comment.
SELECT c.id, c.uuid, c.body, c.author_user_id, c.created_at, c.edited_at,
       u.uuid AS author_uuid, u.name AS author_name, u.surname AS author_surname
FROM work_comments c
LEFT JOIN users u ON u.id = c.author_user_id
WHERE c.organization_id = sqlc.arg(organization_id) AND c.task_id = sqlc.arg(task_id)
  AND (sqlc.narg(id)::bigint IS NULL OR c.id = sqlc.narg(id)::bigint)
ORDER BY c.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkComments :one
SELECT COUNT(*)::bigint FROM work_comments
WHERE organization_id = sqlc.arg(organization_id) AND task_id = sqlc.arg(task_id);

-- name: GetWorkCommentByUUID :one
SELECT * FROM work_comments
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: CreateWorkComment :one
INSERT INTO work_comments (organization_id, task_id, author_user_id, body)
VALUES (sqlc.arg(organization_id), sqlc.arg(task_id), sqlc.arg(author_user_id), sqlc.arg(body))
RETURNING *;

-- name: EditWorkComment :exec
-- Keeps the text it had.
WITH kept AS (
    INSERT INTO work_comment_edits (organization_id, comment_id, previous_body)
    SELECT c.organization_id, c.id, c.body FROM work_comments c
    WHERE c.organization_id = sqlc.arg(organization_id) AND c.id = sqlc.arg(id)
)
UPDATE work_comments w SET body = sqlc.arg(body), edited_at = now()
WHERE w.organization_id = sqlc.arg(organization_id) AND w.id = sqlc.arg(id);

-- name: DeleteWorkComment :execrows
DELETE FROM work_comments
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: ListWorkCommentEdits :many
-- Oldest first: previous_body of the first row is the original text.
SELECT previous_body, created_at FROM work_comment_edits
WHERE organization_id = sqlc.arg(organization_id) AND comment_id = sqlc.arg(comment_id)
ORDER BY id;

-- name: ListWorkCommentMentions :many
SELECT m.comment_id, m.user_id, u.uuid, u.name, u.surname
FROM work_comment_mentions m
JOIN users u ON u.id = m.user_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.comment_id = ANY(sqlc.arg(comment_ids)::bigint[])
ORDER BY m.comment_id, u.name, u.surname, u.id;

-- name: SetWorkCommentMentions :exec
-- Makes the people the comment mentions equal to user_ids.
WITH gone AS (
    DELETE FROM work_comment_mentions d
    WHERE d.organization_id = sqlc.arg(organization_id) AND d.comment_id = sqlc.arg(comment_id)
      AND NOT d.user_id = ANY(sqlc.arg(user_ids)::bigint[])
)
INSERT INTO work_comment_mentions (organization_id, comment_id, user_id)
SELECT sqlc.arg(organization_id), sqlc.arg(comment_id), unnest(sqlc.arg(user_ids)::bigint[])
ON CONFLICT DO NOTHING;

-- name: UserUsesWork :one
-- Whether the user is a member with tenant.work.access: the outer gate, for
-- code that asks for somebody else than the caller.
SELECT EXISTS (
    SELECT 1 FROM organization_members om
    JOIN organization_member_roles omr ON omr.organization_id = om.organization_id AND omr.member_id = om.id
    JOIN roles r ON r.id = omr.role_id AND r.scope = 'tenant'
    JOIN role_permissions rp ON rp.role_id = r.id
    JOIN permissions p ON p.id = rp.permission_id
    WHERE om.organization_id = sqlc.arg(organization_id) AND om.user_id = sqlc.arg(user_id) AND p.slug = 'tenant.work.access'
)::boolean;
