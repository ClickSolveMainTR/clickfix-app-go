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
