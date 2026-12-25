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
