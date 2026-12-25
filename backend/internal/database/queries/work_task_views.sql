-- Saved views of the task list of a project (TMS-26). One without an owner is
-- shared; a personal one is read by its owner only.

-- name: ListWorkTaskViews :many
SELECT * FROM work_task_views
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
  AND (owner_user_id IS NULL OR owner_user_id = sqlc.arg(user_id)::bigint)
ORDER BY owner_user_id IS NOT NULL, lower(name), id;

-- name: GetWorkTaskView :one
SELECT * FROM work_task_views
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND uuid = sqlc.arg(uuid)
  AND (owner_user_id IS NULL OR owner_user_id = sqlc.arg(user_id)::bigint);

-- name: CreateWorkTaskView :one
INSERT INTO work_task_views (organization_id, project_id, owner_user_id, name, filters)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.narg(owner_user_id), sqlc.arg(name), sqlc.arg(filters))
RETURNING *;

-- name: UpdateWorkTaskView :one
UPDATE work_task_views SET name = sqlc.arg(name), filters = sqlc.arg(filters)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: DeleteWorkTaskView :execrows
DELETE FROM work_task_views WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);
