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

-- name: PageAssignedWorkTasks :many
-- Tasks assigned to the user (CF-289). projects are those the user sees and
-- tasks those dispatched to them (authz ListObjects), so a task of a project
-- they lost stays out. Archived projects and deleted tasks are left out; the
-- nearest due date comes first, tasks without one last.
SELECT t.id, t.number, p.id AS project_id, p.uuid AS project_uuid, p.key AS project_key, p.name AS project_name
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
JOIN work_config_items s ON s.organization_id = t.organization_id AND s.id = t.status_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.assignee_user_id = sqlc.arg(user_id) AND t.deleted_at IS NULL
  AND p.archived_at IS NULL
  AND (t.project_id = ANY(sqlc.arg(projects)::bigint[]) OR t.id = ANY(sqlc.arg(tasks)::bigint[]))
  AND (sqlc.narg(project)::uuid IS NULL OR p.uuid = sqlc.narg(project)::uuid)
  AND s.category::text = ANY(sqlc.arg(categories)::text[])
ORDER BY t.due_date ASC NULLS LAST, p.key, t.number
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountAssignedWorkTasks :one
-- Same filters as PageAssignedWorkTasks.
SELECT COUNT(*)::bigint
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
JOIN work_config_items s ON s.organization_id = t.organization_id AND s.id = t.status_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.assignee_user_id = sqlc.arg(user_id) AND t.deleted_at IS NULL
  AND p.archived_at IS NULL
  AND (t.project_id = ANY(sqlc.arg(projects)::bigint[]) OR t.id = ANY(sqlc.arg(tasks)::bigint[]))
  AND (sqlc.narg(project)::uuid IS NULL OR p.uuid = sqlc.narg(project)::uuid)
  AND s.category::text = ANY(sqlc.arg(categories)::text[]);
