-- Dependencies between tasks (TMS-23).

-- name: ListWorkTaskDependencies :many
-- The tasks on the other end of each dependency of the task. blocks tells
-- that the task blocks the other one; otherwise it waits for it.
SELECT (d.blocker_id = sqlc.arg(task_id)::bigint)::boolean AS blocks, o.uuid, o.number, o.title,
       s.uuid AS status_uuid, s.name AS status_name, s.color AS status_color, s.category AS status_category
FROM work_task_dependencies d
JOIN work_tasks o ON o.organization_id = d.organization_id
    AND o.id = CASE WHEN d.blocker_id = sqlc.arg(task_id)::bigint THEN d.blocked_id ELSE d.blocker_id END
JOIN work_config_items s ON s.organization_id = o.organization_id AND s.id = o.status_id
WHERE d.organization_id = sqlc.arg(organization_id) AND d.project_id = sqlc.arg(project_id)
  AND (d.blocked_id = sqlc.arg(task_id)::bigint OR d.blocker_id = sqlc.arg(task_id)::bigint)
ORDER BY o.number;

-- name: WorkTaskWaitsFor :one
-- Whether the task is other or waits for it, directly or through others.
WITH RECURSIVE up AS (
    SELECT sqlc.arg(id)::bigint AS id
    UNION
    SELECT d.blocker_id FROM work_task_dependencies d JOIN up ON d.blocked_id = up.id
    WHERE d.organization_id = sqlc.arg(organization_id) AND d.project_id = sqlc.arg(project_id)
)
SELECT EXISTS (SELECT 1 FROM up WHERE up.id = sqlc.arg(other)::bigint)::boolean;

-- name: AddWorkTaskDependency :execrows
INSERT INTO work_task_dependencies (organization_id, project_id, blocked_id, blocker_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(blocked_id), sqlc.arg(blocker_id))
ON CONFLICT DO NOTHING;

-- name: RemoveWorkTaskDependency :one
-- Whichever way it goes between the two; there is at most one.
DELETE FROM work_task_dependencies
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
  AND ((blocked_id = sqlc.arg(task_id)::bigint AND blocker_id = sqlc.arg(other_id)::bigint)
    OR (blocked_id = sqlc.arg(other_id)::bigint AND blocker_id = sqlc.arg(task_id)::bigint))
RETURNING blocked_id;

-- name: DropWorkTaskDependencies :exec
-- Deleted tasks neither block nor wait.
DELETE FROM work_task_dependencies
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
  AND (blocked_id = ANY(sqlc.arg(task_ids)::bigint[]) OR blocker_id = ANY(sqlc.arg(task_ids)::bigint[]));

-- name: WorkStatusCategory :one
SELECT category FROM work_config_items
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND kind = 'status';
