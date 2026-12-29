-- Milestones of work management (TMS-33).

-- name: CreateWorkMilestone :one
INSERT INTO work_milestones (organization_id, project_id, name, description, due_date, created_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(name), sqlc.arg(description),
        sqlc.narg(due_date), sqlc.arg(created_by))
RETURNING *;

-- name: GetWorkMilestone :one
SELECT * FROM work_milestones
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: ListWorkMilestones :many
-- The milestones of a project with what is linked to them; with id only that
-- one. Cancelled and deleted tasks do not count.
SELECT sqlc.embed(m),
       count(t.id) AS tasks,
       count(t.id) FILTER (WHERE i.category = 'done') AS done_tasks,
       COALESCE(sum(t.story_points), 0)::bigint AS points,
       COALESCE(sum(t.story_points) FILTER (WHERE i.category = 'done'), 0)::bigint AS done_points
FROM work_milestones m
LEFT JOIN (
    work_tasks t JOIN work_config_items i
      ON i.organization_id = t.organization_id AND i.id = t.status_id AND i.category IS DISTINCT FROM 'cancelled'
) ON t.organization_id = m.organization_id AND t.milestone_id = m.id AND t.deleted_at IS NULL
WHERE m.organization_id = sqlc.arg(organization_id) AND m.project_id = sqlc.arg(project_id)
  AND (sqlc.narg(id)::bigint IS NULL OR m.id = sqlc.narg(id)::bigint)
GROUP BY m.id
ORDER BY m.due_date NULLS LAST, m.id;

-- name: ListWorkMilestoneTasks :many
SELECT t.id, t.uuid, t.number, t.title, t.story_points,
       i.name AS status_name, i.category AS status_category,
       u.uuid AS assignee_uuid, u.name AS assignee_name, u.surname AS assignee_surname
FROM work_tasks t
JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.status_id
LEFT JOIN users u ON u.id = t.assignee_user_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.milestone_id = sqlc.arg(milestone_id) AND t.deleted_at IS NULL
ORDER BY t.number;

-- name: UpdateWorkMilestone :exec
UPDATE work_milestones
SET name = sqlc.arg(name), description = sqlc.arg(description), due_date = sqlc.narg(due_date)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: DeleteWorkMilestone :exec
DELETE FROM work_milestones
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: SetWorkTaskMilestone :exec
UPDATE work_tasks SET milestone_id = sqlc.narg(milestone_id)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: ClearWorkMilestoneTasks :exec
UPDATE work_tasks SET milestone_id = NULL
WHERE organization_id = sqlc.arg(organization_id) AND milestone_id = sqlc.arg(milestone_id);
