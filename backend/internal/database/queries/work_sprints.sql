-- Sprints of work management (TMS-32).

-- name: CreateWorkSprint :one
INSERT INTO work_sprints (organization_id, project_id, name, goal, start_date, end_date, created_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(name), sqlc.arg(goal),
        sqlc.arg(start_date), sqlc.arg(end_date), sqlc.arg(created_by))
RETURNING *;

-- name: GetWorkSprint :one
SELECT * FROM work_sprints
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: ListWorkSprints :many
-- The sprints of a project with what is in them now; with id only that one.
-- Cancelled and deleted tasks do not count.
SELECT sqlc.embed(s),
       count(t.id) AS tasks,
       count(t.id) FILTER (WHERE i.category = 'done') AS done_tasks,
       COALESCE(sum(t.story_points), 0)::bigint AS points,
       COALESCE(sum(t.story_points) FILTER (WHERE i.category = 'done'), 0)::bigint AS done_points
FROM work_sprints s
LEFT JOIN (
    work_tasks t JOIN work_config_items i
      ON i.organization_id = t.organization_id AND i.id = t.status_id AND i.category IS DISTINCT FROM 'cancelled'
) ON t.organization_id = s.organization_id AND t.sprint_id = s.id AND t.deleted_at IS NULL
WHERE s.organization_id = sqlc.arg(organization_id) AND s.project_id = sqlc.arg(project_id)
  AND (sqlc.narg(id)::bigint IS NULL OR s.id = sqlc.narg(id)::bigint)
GROUP BY s.id
ORDER BY (s.status = 'closed'), s.start_date, s.id;

-- name: ListWorkSprintTasks :many
SELECT t.id, t.uuid, t.number, t.title, t.story_points,
       i.name AS status_name, i.category AS status_category,
       u.uuid AS assignee_uuid, u.name AS assignee_name, u.surname AS assignee_surname
FROM work_tasks t
JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.status_id
LEFT JOIN users u ON u.id = t.assignee_user_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.sprint_id = sqlc.arg(sprint_id) AND t.deleted_at IS NULL
ORDER BY t.number;

-- name: UpdateWorkSprint :exec
UPDATE work_sprints
SET name = sqlc.arg(name), goal = sqlc.arg(goal), start_date = sqlc.arg(start_date), end_date = sqlc.arg(end_date)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: StartWorkSprint :exec
UPDATE work_sprints SET status = 'active'
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: CloseWorkSprint :exec
-- now() is the same moment for the tasks moved in this transaction, so the
-- burndown, which stops before closed_at, does not see them leave.
UPDATE work_sprints SET status = 'closed', closed_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: DeleteWorkSprint :exec
DELETE FROM work_sprints
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: NextPlannedWorkSprint :one
SELECT * FROM work_sprints
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
  AND status = 'planned' AND id <> sqlc.arg(except_id)
ORDER BY start_date, id
LIMIT 1;

-- name: ListUnfinishedWorkSprintTasks :many
SELECT t.id, t.uuid, t.number FROM work_tasks t
JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.status_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.sprint_id = sqlc.arg(sprint_id) AND t.deleted_at IS NULL
  AND (i.category IS NULL OR i.category NOT IN ('done', 'cancelled'))
ORDER BY t.number;

-- name: SetWorkTaskSprint :exec
UPDATE work_tasks SET sprint_id = sqlc.narg(sprint_id)
WHERE organization_id = sqlc.arg(organization_id) AND id = ANY(sqlc.arg(task_ids)::bigint[]);

-- name: ClearWorkSprintTasks :exec
UPDATE work_tasks SET sprint_id = NULL
WHERE organization_id = sqlc.arg(organization_id) AND sprint_id = sqlc.arg(sprint_id);

-- name: ListWorkSprintLog :many
SELECT task_id, in_scope, done, points, at FROM work_sprint_log
WHERE organization_id = sqlc.arg(organization_id) AND sprint_id = sqlc.arg(sprint_id)
ORDER BY id;
