-- Tasks dispatched to other departments (TMS-61). Closing or deleting a task
-- ends its dispatches by trigger (migration 000271).

-- name: DispatchWorkTask :execrows
-- 0 rows when the department has the task already.
INSERT INTO work_task_dispatches (organization_id, task_id, department_id, dispatched_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(task_id), sqlc.arg(department_id), sqlc.narg(dispatched_by))
ON CONFLICT (organization_id, task_id, department_id) WHERE ended_at IS NULL DO NOTHING;

-- name: WithdrawWorkTask :execrows
UPDATE work_task_dispatches
SET ended_at = now(), end_reason = 'withdrawn', ended_by = sqlc.narg(ended_by)
WHERE organization_id = sqlc.arg(organization_id) AND task_id = sqlc.arg(task_id)
  AND department_id = sqlc.arg(department_id) AND ended_at IS NULL;

-- name: UnassignWorkTask :exec
UPDATE work_tasks SET assignee_user_id = NULL, version = version + 1
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: ListWorkTaskDispatches :many
-- The open dispatches of one task.
SELECT d.uuid, d.name, d.color, w.created_at
FROM work_task_dispatches w
JOIN departments d ON d.organization_id = w.organization_id AND d.id = w.department_id
WHERE w.organization_id = sqlc.arg(organization_id) AND w.task_id = sqlc.arg(task_id) AND w.ended_at IS NULL
ORDER BY w.id;

-- name: PageDispatchedWorkTasks :many
-- ids are the tasks dispatched to the caller (authz ListObjects); newest first.
SELECT t.id, t.number, p.id AS project_id, p.uuid AS project_uuid, p.key AS project_key, p.name AS project_name
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.id = ANY(sqlc.arg(ids)::bigint[]) AND t.deleted_at IS NULL
ORDER BY t.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);
