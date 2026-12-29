-- The chat message a task was opened from (TMS-43). Every query is scoped by
-- organization_id; who may read the thread is decided by the caller.

-- name: GetWorkSourceMessage :one
SELECT m.id, t.id AS thread_id, t.uuid AS thread_uuid, t.kind,
       (m.deleted_at IS NOT NULL)::boolean AS deleted,
       EXISTS (SELECT 1 FROM internal_thread_members x
               WHERE x.organization_id = t.organization_id AND x.thread_id = t.id AND x.user_id = sqlc.arg(user_id)) AS is_member
FROM internal_messages m
JOIN internal_threads t ON t.organization_id = m.organization_id AND t.id = m.thread_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.uuid = sqlc.arg(uuid);

-- name: InsertWorkTaskSource :exec
INSERT INTO work_task_sources (organization_id, task_id, message_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(task_id), sqlc.arg(message_id));

-- name: GetWorkTaskSource :one
SELECT m.uuid AS message_uuid, t.uuid AS thread_uuid, t.kind, t.title,
       EXISTS (SELECT 1 FROM internal_thread_members x
               WHERE x.organization_id = t.organization_id AND x.thread_id = t.id AND x.user_id = sqlc.arg(user_id)) AS is_member
FROM work_task_sources s
JOIN internal_messages m ON m.organization_id = s.organization_id AND m.id = s.message_id
JOIN internal_threads t ON t.organization_id = m.organization_id AND t.id = m.thread_id
WHERE s.organization_id = sqlc.arg(organization_id) AND s.task_id = sqlc.arg(task_id);

-- name: ListWorkTasksByMessages :many
SELECT m.uuid AS message_uuid, k.id, k.uuid, k.project_id, p.key AS project_key, k.number, k.title
FROM internal_messages m
JOIN work_task_sources s ON s.organization_id = m.organization_id AND s.message_id = m.id
JOIN work_tasks k ON k.organization_id = s.organization_id AND k.id = s.task_id
JOIN work_projects p ON p.organization_id = k.organization_id AND p.id = k.project_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.uuid = ANY(sqlc.arg(message_uuids)::uuid[])
  AND k.deleted_at IS NULL
ORDER BY p.key, k.number;
