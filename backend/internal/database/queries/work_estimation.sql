-- Estimation measure of work management (TMS-30).

-- name: GetWorkDepartmentEstimation :one
SELECT estimation_measure FROM work_department_settings
WHERE organization_id = sqlc.arg(organization_id) AND department_id = sqlc.arg(department_id);

-- name: SetWorkDepartmentEstimation :exec
INSERT INTO work_department_settings (organization_id, department_id, estimation_measure)
VALUES (sqlc.arg(organization_id), sqlc.arg(department_id), sqlc.arg(estimation_measure))
ON CONFLICT (organization_id, department_id)
DO UPDATE SET estimation_measure = EXCLUDED.estimation_measure, updated_at = now();

-- name: DeleteWorkDepartmentEstimation :execrows
DELETE FROM work_department_settings
WHERE organization_id = sqlc.arg(organization_id) AND department_id = sqlc.arg(department_id);

-- name: WorkProjectEstimationMeasure :one
SELECT COALESCE(p.estimation_measure, ds.estimation_measure, 'none')::text
FROM work_projects p
LEFT JOIN work_department_settings ds
       ON ds.organization_id = p.organization_id AND ds.department_id = p.owner_department_id
WHERE p.organization_id = sqlc.arg(organization_id) AND p.id = sqlc.arg(id);

-- name: CountUnestimatedWorkTasks :one
-- Tasks in a status that may not be closed as they are.
SELECT COUNT(*)::bigint
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
LEFT JOIN work_department_settings ds
       ON ds.organization_id = p.organization_id AND ds.department_id = p.owner_department_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND t.status_id = sqlc.arg(status_id) AND t.deleted_at IS NULL
  AND CASE COALESCE(p.estimation_measure, ds.estimation_measure, 'none')
          WHEN 'story_points' THEN t.story_points IS NULL
          WHEN 'time_tracking' THEN NOT EXISTS (
              SELECT 1 FROM work_time_entries e
              WHERE e.organization_id = t.organization_id AND e.task_id = t.id AND e.ended_at IS NOT NULL)
          ELSE false
      END;

-- name: ListWorkEstimationHistory :many
-- Finished tasks of a project that have points or, with by_time, recorded
-- time; newest first (TMS-75). Cancelled tasks say nothing about size.
SELECT t.uuid, t.number, t.title, left(t.description, 300)::text AS description, t.story_points,
       COALESCE(e.seconds, 0)::bigint AS seconds
FROM work_tasks t
JOIN work_config_items s ON s.organization_id = t.organization_id AND s.id = t.status_id AND s.category = 'done'
LEFT JOIN LATERAL (
    SELECT SUM(floor(EXTRACT(EPOCH FROM w.ended_at - w.started_at)))::bigint AS seconds
    FROM work_time_entries w
    WHERE w.organization_id = t.organization_id AND w.project_id = t.project_id AND w.task_id = t.id AND w.ended_at IS NOT NULL
) e ON true
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = sqlc.arg(project_id) AND t.deleted_at IS NULL
  AND CASE WHEN sqlc.arg(by_time)::boolean THEN e.seconds > 0 ELSE t.story_points IS NOT NULL END
ORDER BY t.number DESC
LIMIT 100;
