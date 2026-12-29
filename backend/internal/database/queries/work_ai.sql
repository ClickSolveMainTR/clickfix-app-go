-- AI governance of work management (TMS-72).

-- name: GetWorkAISettings :one
SELECT * FROM work_ai_settings
WHERE organization_id = sqlc.arg(organization_id);

-- name: SaveWorkAISettings :one
INSERT INTO work_ai_settings (organization_id, enabled, customer_data, providers)
VALUES (sqlc.arg(organization_id), sqlc.arg(enabled), sqlc.arg(customer_data), sqlc.arg(providers)::text[])
ON CONFLICT (organization_id)
DO UPDATE SET enabled = EXCLUDED.enabled, customer_data = EXCLUDED.customer_data, providers = EXCLUDED.providers
RETURNING *;

-- name: WorkProjectAIEnabled :one
-- The setting of the project, or its privacy when it has none.
SELECT COALESCE(ai_enabled, privacy <> 'private')::boolean FROM work_projects
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: ListWorkChannelThreadText :many
-- A message with its replies, for a summary (TMS-73): the message first, then
-- the replies, newest first. Deleted ones are left out.
SELECT x.body, (x.parent_id IS NULL)::boolean AS is_root
FROM internal_messages x
WHERE x.organization_id = sqlc.arg(organization_id) AND x.thread_id = sqlc.arg(thread_id)
  AND (x.id = sqlc.arg(message_id)::bigint OR x.parent_id = sqlc.arg(message_id)::bigint)
  AND x.deleted_at IS NULL
ORDER BY (x.parent_id IS NULL) DESC, x.id DESC
LIMIT sqlc.arg(limit_count);
