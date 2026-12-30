-- Reports of work management (TMS-78).

-- name: RefreshWorkReports :execrows
-- Writes the day of every project that is not archived, or of those of one
-- organization. All five categories get a row, so an emptied one reads zero.
-- Deleted tasks and running timers do not count.
INSERT INTO work_report_daily (organization_id, project_id, day, category, tasks, points, seconds)
SELECT p.organization_id, p.id, sqlc.arg(day)::date, c.category,
       count(t.id), COALESCE(sum(t.story_points), 0)::bigint, COALESCE(sum(t.seconds), 0)::bigint
FROM work_projects p
CROSS JOIN unnest(ARRAY['todo', 'in_progress', 'in_review', 'done', 'cancelled']) AS c (category)
LEFT JOIN (
    SELECT wt.organization_id, wt.project_id, wt.id, wt.story_points, i.category, e.seconds
    FROM work_tasks wt
    JOIN work_config_items i ON i.organization_id = wt.organization_id AND i.id = wt.status_id
    LEFT JOIN (
        SELECT organization_id, task_id, SUM(floor(EXTRACT(EPOCH FROM ended_at - started_at))) AS seconds
        FROM work_time_entries
        WHERE ended_at IS NOT NULL
        GROUP BY organization_id, task_id
    ) e ON e.organization_id = wt.organization_id AND e.task_id = wt.id
    WHERE wt.deleted_at IS NULL
) t ON t.organization_id = p.organization_id AND t.project_id = p.id AND t.category = c.category
WHERE p.archived_at IS NULL
  AND (sqlc.narg(organization_id)::bigint IS NULL OR p.organization_id = sqlc.narg(organization_id)::bigint)
GROUP BY p.organization_id, p.id, c.category
ON CONFLICT (organization_id, project_id, day, category)
DO UPDATE SET tasks = EXCLUDED.tasks, points = EXCLUDED.points, seconds = EXCLUDED.seconds, refreshed_at = now();

-- name: ListWorkReportRows :many
-- The newest day of each of the projects, one row per category, or one row
-- without one before the first refresh. With department_id only the projects
-- that department owns and that are not archived.
SELECT p.id AS project_id, p.uuid AS project_uuid, p.key AS project_key, p.name AS project_name,
       COALESCE(p.estimation_measure, ds.estimation_measure, 'none')::text AS measure,
       r.category, r.tasks, r.points, r.seconds, r.refreshed_at
FROM work_projects p
LEFT JOIN work_department_settings ds
       ON ds.organization_id = p.organization_id AND ds.department_id = p.owner_department_id
LEFT JOIN work_report_daily r
       ON r.organization_id = p.organization_id AND r.project_id = p.id
      AND r.day = (SELECT max(x.day) FROM work_report_daily x
                   WHERE x.organization_id = p.organization_id AND x.project_id = p.id)
WHERE p.organization_id = sqlc.arg(organization_id) AND p.id = ANY(sqlc.arg(project_ids)::bigint[])
  AND (sqlc.narg(department_id)::bigint IS NULL
       OR (p.owner_department_id = sqlc.narg(department_id)::bigint AND p.archived_at IS NULL))
ORDER BY p.key;

-- The dashboards (TMS-79). The callers pass only projects the reader sees.

-- name: ListWorkReportTrend :many
-- Open and done tasks of the projects per day of the daily rows, from a day on.
SELECT r.day,
       COALESCE(sum(r.tasks) FILTER (WHERE r.category IN ('todo', 'in_progress', 'in_review')), 0)::bigint AS open,
       COALESCE(sum(r.tasks) FILTER (WHERE r.category = 'done'), 0)::bigint AS done
FROM work_report_daily r
WHERE r.organization_id = sqlc.arg(organization_id) AND r.project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND r.day >= sqlc.arg(since)::date
GROUP BY r.day
ORDER BY r.day;

-- name: ListWorkReportWorkload :many
-- What is unfinished per assignee; the row without a user is the unassigned
-- work. With only_user only the row of that person.
SELECT u.uuid AS user_uuid, u.name AS user_name, u.surname AS user_surname,
       count(*) AS open,
       count(*) FILTER (WHERE i.category = 'in_progress') AS in_progress,
       count(*) FILTER (WHERE t.due_date < sqlc.arg(today)::date) AS overdue,
       COALESCE(sum(t.story_points) FILTER (WHERE COALESCE(p.estimation_measure, ds.estimation_measure) = 'story_points'), 0)::bigint AS points
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
LEFT JOIN work_department_settings ds
       ON ds.organization_id = p.organization_id AND ds.department_id = p.owner_department_id
JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.status_id
LEFT JOIN users u ON u.id = t.assignee_user_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND t.deleted_at IS NULL
  AND (i.category IS NULL OR i.category NOT IN ('done', 'cancelled'))
  AND (sqlc.narg(only_user)::bigint IS NULL OR t.assignee_user_id = sqlc.narg(only_user)::bigint)
GROUP BY u.id
ORDER BY (u.id IS NULL), count(*) DESC, lower(u.name), u.id;

-- name: ListWorkReportSLA :many
-- How the clocks of the requests of the projects ended since a moment: a
-- breach counts when it happened, a met clock when it was completed. Only
-- first_response and resolution; next_response keeps its last turn only.
SELECT m.metric,
       count(*) FILTER (WHERE m.breached_at IS NULL) AS met,
       count(*) FILTER (WHERE m.breached_at IS NOT NULL) AS breached
FROM work_requests r
JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id AND c.deleted_at IS NULL
JOIN conversation_sla_metrics m ON m.organization_id = r.organization_id AND m.conversation_id = r.conversation_id
WHERE r.organization_id = sqlc.arg(organization_id) AND r.project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND m.metric IN ('first_response', 'resolution')
  AND COALESCE(m.breached_at, m.completed_at) >= sqlc.arg(since)::timestamptz
GROUP BY m.metric;
