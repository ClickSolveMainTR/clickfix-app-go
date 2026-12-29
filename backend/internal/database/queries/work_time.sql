-- Time tracking of work management (TMS-31). Seconds are whole seconds per
-- entry; running timers do not count in totals.

-- name: LockWorkTimeUser :exec
-- Held while the entries of one person are written, so that they cannot
-- overlap. Take it after the lock of a project.
SELECT pg_advisory_xact_lock(hashtextextended('work-time:' || sqlc.arg(organization_id)::bigint::text || ':' || sqlc.arg(user_id)::bigint::text, 0));

-- name: CreateWorkTimeEntry :one
INSERT INTO work_time_entries (organization_id, project_id, task_id, user_id, started_at, ended_at, note, manual)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(task_id), sqlc.arg(user_id),
        sqlc.arg(started_at), sqlc.narg(ended_at), sqlc.arg(note), sqlc.arg(manual))
RETURNING *;

-- name: GetWorkTimeEntry :one
SELECT e.* FROM work_time_entries e
JOIN work_tasks t ON t.organization_id = e.organization_id AND t.id = e.task_id AND t.deleted_at IS NULL
WHERE e.organization_id = sqlc.arg(organization_id) AND e.uuid = sqlc.arg(uuid);

-- name: GetRunningWorkTimeEntry :one
SELECT * FROM work_time_entries
WHERE organization_id = sqlc.arg(organization_id) AND user_id = sqlc.arg(user_id) AND ended_at IS NULL;

-- name: ListWorkTimeEntries :many
-- Entries of one task, newest first; with id only that entry.
SELECT e.id, e.uuid, e.started_at, e.ended_at, e.note, e.manual, e.user_id,
       u.uuid AS user_uuid, u.name AS user_name, u.surname AS user_surname,
       t.uuid AS task_uuid, t.number AS task_number, t.title AS task_title,
       p.uuid AS project_uuid, p.key AS project_key, p.name AS project_name
FROM work_time_entries e
JOIN users u ON u.id = e.user_id
JOIN work_tasks t ON t.organization_id = e.organization_id AND t.id = e.task_id
JOIN work_projects p ON p.organization_id = e.organization_id AND p.id = e.project_id
WHERE e.organization_id = sqlc.arg(organization_id) AND e.task_id = sqlc.arg(task_id)
  AND (sqlc.narg(id)::bigint IS NULL OR e.id = sqlc.narg(id)::bigint)
ORDER BY e.started_at DESC, e.id DESC
LIMIT sqlc.arg(limit_count);

-- name: UpdateWorkTimeEntry :exec
UPDATE work_time_entries
SET started_at = sqlc.arg(started_at), ended_at = sqlc.narg(ended_at), note = sqlc.arg(note)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: DeleteWorkTimeEntry :execrows
DELETE FROM work_time_entries
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: StopWorkTaskTimers :many
UPDATE work_time_entries SET ended_at = GREATEST(date_trunc('second', now()), started_at)
WHERE organization_id = sqlc.arg(organization_id) AND task_id = ANY(sqlc.arg(task_ids)::bigint[]) AND ended_at IS NULL
RETURNING id, uuid;

-- name: WorkTimeOverlaps :one
-- Whether another entry of the person covers part of the range. A running
-- timer reaches up to now.
SELECT EXISTS (
    SELECT 1 FROM work_time_entries e
    JOIN work_tasks t ON t.organization_id = e.organization_id AND t.id = e.task_id AND t.deleted_at IS NULL
    WHERE e.organization_id = sqlc.arg(organization_id) AND e.user_id = sqlc.arg(user_id) AND e.id <> sqlc.arg(except_id)
      AND e.started_at < sqlc.arg(ended_at)::timestamptz AND COALESCE(e.ended_at, now()) > sqlc.arg(started_at)::timestamptz
)::boolean;

-- name: WorkTaskIsDone :one
SELECT (s.category = 'done')::boolean
FROM work_tasks t
JOIN work_config_items s ON s.organization_id = t.organization_id AND s.id = t.status_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.id = sqlc.arg(id);

-- name: CountFinishedWorkTimeEntries :one
SELECT COUNT(*)::bigint FROM work_time_entries
WHERE organization_id = sqlc.arg(organization_id) AND task_id = sqlc.arg(task_id) AND ended_at IS NOT NULL;

-- name: SumWorkTimeByUser :many
-- Totals per person of a project; with task_id only of that task.
SELECT u.uuid AS user_uuid, u.name AS user_name, u.surname AS user_surname,
       SUM(floor(EXTRACT(EPOCH FROM e.ended_at - e.started_at)))::bigint AS seconds
FROM work_time_entries e
JOIN users u ON u.id = e.user_id
JOIN work_tasks t ON t.organization_id = e.organization_id AND t.id = e.task_id AND t.deleted_at IS NULL
WHERE e.organization_id = sqlc.arg(organization_id) AND e.project_id = sqlc.arg(project_id) AND e.ended_at IS NOT NULL
  AND (sqlc.narg(task_id)::bigint IS NULL OR e.task_id = sqlc.narg(task_id)::bigint)
GROUP BY u.id
ORDER BY seconds DESC, u.id;

-- name: SumWorkTimeByTask :many
SELECT t.uuid AS task_uuid, p.key AS project_key, t.number AS task_number, t.title AS task_title,
       SUM(floor(EXTRACT(EPOCH FROM e.ended_at - e.started_at)))::bigint AS seconds
FROM work_time_entries e
JOIN work_tasks t ON t.organization_id = e.organization_id AND t.id = e.task_id AND t.deleted_at IS NULL
JOIN work_projects p ON p.organization_id = e.organization_id AND p.id = e.project_id
WHERE e.organization_id = sqlc.arg(organization_id) AND e.project_id = sqlc.arg(project_id) AND e.ended_at IS NOT NULL
GROUP BY t.id, p.key
ORDER BY seconds DESC, t.number;
