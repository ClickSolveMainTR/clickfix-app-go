-- Calendar of work management (TMS-35). ids are the projects the caller may
-- see; from is inclusive, to exclusive. Nothing of a deleted task is returned
-- and a cancelled one is left out.

-- name: ListWorkCalendarTasks :many
SELECT t.uuid, t.number, t.title, t.due_date, p.uuid AS project_uuid, p.key AS project_key, p.name AS project_name,
       (i.category IS NOT DISTINCT FROM 'done')::boolean AS done
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.status_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = ANY(sqlc.arg(ids)::bigint[])
  AND t.deleted_at IS NULL AND i.category IS DISTINCT FROM 'cancelled'
  AND t.due_date >= sqlc.arg(from_date)::date AND t.due_date < sqlc.arg(to_date)::date
ORDER BY t.due_date, p.key, t.number
LIMIT sqlc.arg(limit_count);

-- name: ListWorkCalendarSprints :many
SELECT s.uuid, s.name, s.start_date, s.end_date, s.status, p.uuid AS project_uuid, p.name AS project_name
FROM work_sprints s
JOIN work_projects p ON p.organization_id = s.organization_id AND p.id = s.project_id
WHERE s.organization_id = sqlc.arg(organization_id) AND s.project_id = ANY(sqlc.arg(ids)::bigint[])
  AND s.start_date < sqlc.arg(to_date)::date AND s.end_date >= sqlc.arg(from_date)::date
ORDER BY s.start_date, s.id;

-- name: ListWorkCalendarMilestones :many
-- A milestone is done when it has tasks and all of them are.
SELECT m.uuid, m.name, m.due_date, p.uuid AS project_uuid, p.name AS project_name,
       (count(t.id) > 0 AND count(t.id) = count(t.id) FILTER (WHERE i.category = 'done'))::boolean AS done
FROM work_milestones m
JOIN work_projects p ON p.organization_id = m.organization_id AND p.id = m.project_id
LEFT JOIN (
    work_tasks t JOIN work_config_items i
      ON i.organization_id = t.organization_id AND i.id = t.status_id AND i.category IS DISTINCT FROM 'cancelled'
) ON t.organization_id = m.organization_id AND t.milestone_id = m.id AND t.deleted_at IS NULL
WHERE m.organization_id = sqlc.arg(organization_id) AND m.project_id = ANY(sqlc.arg(ids)::bigint[])
  AND m.due_date >= sqlc.arg(from_date)::date AND m.due_date < sqlc.arg(to_date)::date
GROUP BY m.id, p.id
ORDER BY m.due_date, m.id;

-- name: ListActiveWorkProjectIDs :many
SELECT id FROM work_projects
WHERE organization_id = sqlc.arg(organization_id) AND id = ANY(sqlc.arg(ids)::bigint[]) AND archived_at IS NULL;
