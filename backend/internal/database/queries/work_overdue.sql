-- CF-297: the managers hear of an overdue task at once.

-- name: GetWorkOverdueSettings :one
SELECT COALESCE(s.enabled, false)::boolean AS enabled
FROM organizations o
LEFT JOIN work_overdue_settings s ON s.organization_id = o.id
WHERE o.id = sqlc.arg(organization_id);

-- name: SaveWorkOverdueSettings :one
INSERT INTO work_overdue_settings (organization_id, enabled, updated_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(enabled), sqlc.narg(updated_by))
ON CONFLICT (organization_id) DO UPDATE SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by
RETURNING enabled;

-- name: ListWorkOverdueOrganizations :many
-- Platform-wide job: the organizations that turned it on.
SELECT s.organization_id, o.timezone
FROM work_overdue_settings s
JOIN organizations o ON o.id = s.organization_id
WHERE s.enabled
ORDER BY s.organization_id;

-- name: ClaimWorkOverdueTasks :many
-- The unfinished tasks of active projects whose due date passed before today
-- (in the organization's time zone) and that were not told for that date;
-- claiming them records the notice, so a task is told once per date.
WITH due AS (
    SELECT t.organization_id, t.id, t.due_date
    FROM work_tasks t
    JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id AND p.archived_at IS NULL
    JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.status_id
    WHERE t.organization_id = sqlc.arg(organization_id) AND t.deleted_at IS NULL
      AND t.due_date < sqlc.arg(today)::date
      AND (i.category IS NULL OR i.category NOT IN ('done', 'cancelled'))
      AND NOT EXISTS (SELECT 1 FROM work_task_overdue_notices n
                      WHERE n.organization_id = t.organization_id AND n.task_id = t.id AND n.due_date = t.due_date)
    ORDER BY t.due_date, t.id
    LIMIT sqlc.arg(max_tasks)
), claimed AS (
    INSERT INTO work_task_overdue_notices (organization_id, task_id, due_date)
    SELECT organization_id, id, due_date FROM due
    ON CONFLICT DO NOTHING
    RETURNING task_id
)
SELECT t.id, t.uuid, t.number, t.title, t.due_date, t.assignee_user_id,
       p.id AS project_id, p.key AS project_key, p.name AS project_name, p.owner_department_id
FROM claimed c
JOIN work_tasks t ON t.organization_id = sqlc.arg(organization_id) AND t.id = c.task_id
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
ORDER BY t.due_date, t.id;

-- name: ListWorkOverdueManagers :many
-- The managers of a project: its own and those of its owner department, as
-- the access tuples give them (a person, a team, a department), active now.
-- The caller checks that each may still see the project.
WITH given AS (
    SELECT w.subject_type, w.subject_id
    FROM work_relation_tuples w
    WHERE w.organization_id = sqlc.arg(organization_id) AND w.relation = 'manager'
      AND ((w.object_type = 'project' AND w.object_id = sqlc.arg(project_id))
        OR (w.object_type = 'department' AND w.object_id = sqlc.arg(department_id)))
      AND (w.expires_at IS NULL OR (w.starts_at <= now() AND w.expires_at > now()))
), people AS (
    SELECT g.subject_id AS user_id FROM given g WHERE g.subject_type = 'user'
    UNION
    SELECT tm.user_id FROM given g
    JOIN team_members tm ON tm.organization_id = sqlc.arg(organization_id) AND tm.team_id = g.subject_id
    WHERE g.subject_type = 'team'
    UNION
    SELECT dm.user_id FROM given g
    JOIN department_members dm ON dm.organization_id = sqlc.arg(organization_id) AND dm.department_id = g.subject_id
    WHERE g.subject_type = 'department'
)
SELECT x.user_id::bigint AS user_id
FROM people x
JOIN users u ON u.id = x.user_id AND u.status = 'active' AND u.deleted_at IS NULL
ORDER BY x.user_id;
