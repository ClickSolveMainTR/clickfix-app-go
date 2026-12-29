-- Monitors of project environments (TMS-57).

-- name: ListWorkEnvironmentMonitors :many
SELECT em.uuid, em.provider, em.external_name, e.uuid AS environment_uuid,
       m.uuid AS monitor_uuid, m.name AS monitor_name, m.last_up, m.last_checked_at,
       em.last_up AS external_up, em.last_checked_at AS external_checked_at
FROM work_environment_monitors em
JOIN work_project_environments e ON e.organization_id = em.organization_id AND e.id = em.environment_id
LEFT JOIN uptime_monitors m ON m.organization_id = em.organization_id AND m.id = em.uptime_monitor_id
WHERE em.organization_id = sqlc.arg(organization_id) AND em.project_id = sqlc.arg(project_id)
ORDER BY em.id;

-- name: ListWorkMonitorOptions :many
SELECT uuid, name, url FROM uptime_monitors
WHERE organization_id = sqlc.arg(organization_id)
ORDER BY lower(name), id
LIMIT 500;

-- name: GetWorkEnvironmentForMonitor :one
SELECT id FROM work_project_environments
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND uuid = sqlc.arg(uuid);

-- name: GetWorkUptimeMonitorID :one
SELECT id FROM uptime_monitors WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: CountWorkEnvironmentMonitors :one
SELECT count(*) FROM work_environment_monitors
WHERE organization_id = sqlc.arg(organization_id) AND environment_id = sqlc.arg(environment_id);

-- name: CreateWorkEnvironmentMonitor :one
INSERT INTO work_environment_monitors (organization_id, project_id, environment_id, provider, uptime_monitor_id, external_name)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(environment_id), sqlc.arg(provider),
        sqlc.narg(uptime_monitor_id), sqlc.arg(external_name))
RETURNING uuid;

-- name: DeleteWorkEnvironmentMonitor :execrows
DELETE FROM work_environment_monitors
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND uuid = sqlc.arg(uuid);
