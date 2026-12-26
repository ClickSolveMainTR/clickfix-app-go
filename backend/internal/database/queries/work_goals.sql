-- Goals of work management (TMS-34).

-- name: ListWorkGoals :many
-- Every goal of the organization; the use case leaves out what the caller may
-- not see. A goal is small and there are few, so the tree is read whole.
SELECT sqlc.embed(g), d.uuid AS department_uuid, d.name AS department_name,
       p.uuid AS project_uuid, p.name AS project_name
FROM work_goals g
LEFT JOIN departments d ON d.organization_id = g.organization_id AND d.id = g.department_id
LEFT JOIN work_projects p ON p.organization_id = g.organization_id AND p.id = g.project_id
WHERE g.organization_id = sqlc.arg(organization_id)
ORDER BY g.due_date NULLS LAST, lower(g.name), g.id;

-- name: ListWorkGoalTasks :many
-- Deleted and cancelled tasks do not count.
SELECT l.goal_id, t.uuid, t.number, t.title, t.project_id, p.key AS project_key,
       (i.category IS NOT DISTINCT FROM 'done')::boolean AS done
FROM work_goal_tasks l
JOIN work_tasks t ON t.organization_id = l.organization_id AND t.id = l.task_id AND t.deleted_at IS NULL
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.status_id AND i.category IS DISTINCT FROM 'cancelled'
WHERE l.organization_id = sqlc.arg(organization_id)
ORDER BY p.key, t.number;

-- name: ListWorkGoalMilestones :many
SELECT l.goal_id, m.uuid, m.name, m.project_id, p.name AS project_name,
       count(t.id) AS tasks, count(t.id) FILTER (WHERE i.category = 'done') AS done_tasks
FROM work_goal_milestones l
JOIN work_milestones m ON m.organization_id = l.organization_id AND m.id = l.milestone_id
JOIN work_projects p ON p.organization_id = m.organization_id AND p.id = m.project_id
LEFT JOIN (
    work_tasks t JOIN work_config_items i
      ON i.organization_id = t.organization_id AND i.id = t.status_id AND i.category IS DISTINCT FROM 'cancelled'
) ON t.organization_id = m.organization_id AND t.milestone_id = m.id AND t.deleted_at IS NULL
WHERE l.organization_id = sqlc.arg(organization_id)
GROUP BY l.goal_id, m.id, p.id
ORDER BY lower(m.name), m.id;

-- name: LockWorkGoalOrganization :exec
-- Serializes changes of the goal tree of one organization.
SELECT pg_advisory_xact_lock(hashtextextended('work_goals', sqlc.arg(organization_id)::bigint));

-- name: CountWorkGoals :one
SELECT count(*) FROM work_goals WHERE organization_id = sqlc.arg(organization_id);

-- name: CreateWorkGoal :one
INSERT INTO work_goals (organization_id, parent_id, department_id, project_id, name, description, due_date, created_by)
VALUES (sqlc.arg(organization_id), sqlc.narg(parent_id), sqlc.narg(department_id), sqlc.narg(project_id),
        sqlc.arg(name), sqlc.arg(description), sqlc.narg(due_date), sqlc.narg(created_by))
RETURNING *;

-- name: UpdateWorkGoal :exec
UPDATE work_goals SET name = sqlc.arg(name), description = sqlc.arg(description), due_date = sqlc.narg(due_date)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: DeleteWorkGoal :exec
-- The goals below it go with it.
DELETE FROM work_goals WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: AddWorkGoalTask :execrows
INSERT INTO work_goal_tasks (organization_id, goal_id, task_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(goal_id), sqlc.arg(task_id)) ON CONFLICT DO NOTHING;

-- name: RemoveWorkGoalTask :execrows
DELETE FROM work_goal_tasks
WHERE organization_id = sqlc.arg(organization_id) AND goal_id = sqlc.arg(goal_id) AND task_id = sqlc.arg(task_id);

-- name: AddWorkGoalMilestone :execrows
INSERT INTO work_goal_milestones (organization_id, goal_id, milestone_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(goal_id), sqlc.arg(milestone_id)) ON CONFLICT DO NOTHING;

-- name: RemoveWorkGoalMilestone :execrows
DELETE FROM work_goal_milestones
WHERE organization_id = sqlc.arg(organization_id) AND goal_id = sqlc.arg(goal_id) AND milestone_id = sqlc.arg(milestone_id);
