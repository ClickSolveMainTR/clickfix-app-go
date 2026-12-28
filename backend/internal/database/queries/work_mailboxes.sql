-- E-mail inboxes of projects and departments (TMS-48).

-- name: GetWorkMailbox :one
-- Where the new conversations of an inbox go; no row: just the inbox.
SELECT m.project_id, m.department_id,
       p.uuid AS project_uuid, p.key AS project_key, p.name AS project_name,
       d.uuid AS department_uuid, d.name AS department_name, d.color AS department_color
FROM work_mailboxes m
LEFT JOIN work_projects p ON p.organization_id = m.organization_id AND p.id = m.project_id
LEFT JOIN departments d ON d.organization_id = m.organization_id AND d.id = m.department_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.channel_instance_id = sqlc.arg(channel_instance_id);

-- name: LockWorkMailboxChannel :one
-- Two changes of one inbox wait for each other; incoming mail does not.
SELECT id FROM channel_instances
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND deleted_at IS NULL
FOR NO KEY UPDATE;

-- name: SetWorkMailbox :exec
INSERT INTO work_mailboxes (organization_id, channel_instance_id, project_id, department_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(channel_instance_id), sqlc.narg(project_id), sqlc.narg(department_id))
ON CONFLICT (channel_instance_id) DO UPDATE SET project_id = EXCLUDED.project_id, department_id = EXCLUDED.department_id
WHERE work_mailboxes.organization_id = EXCLUDED.organization_id;

-- name: DeleteWorkMailbox :exec
DELETE FROM work_mailboxes
WHERE organization_id = sqlc.arg(organization_id) AND channel_instance_id = sqlc.arg(channel_instance_id);

-- name: ListWorkProjectMailboxes :many
SELECT c.id, c.uuid, c.name, c.status
FROM work_mailboxes m
JOIN channel_instances c ON c.organization_id = m.organization_id AND c.id = m.channel_instance_id AND c.deleted_at IS NULL
WHERE m.organization_id = sqlc.arg(organization_id) AND m.project_id = sqlc.arg(project_id)::bigint
ORDER BY lower(c.name), c.id;
