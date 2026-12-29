-- Requests opened for outages (TMS-59).

-- name: GetWorkOutageSetting :one
SELECT i.uuid AS inbox_uuid, i.name AS inbox_name, c.uuid AS contact_uuid, c.name AS contact_name
FROM work_outage_settings s
JOIN channel_instances i ON i.organization_id = s.organization_id AND i.id = s.inbox_id
JOIN contacts c ON c.organization_id = s.organization_id AND c.id = s.contact_id
WHERE s.organization_id = sqlc.arg(organization_id) AND s.project_id = sqlc.arg(project_id);

-- name: PutWorkOutageSetting :exec
INSERT INTO work_outage_settings (organization_id, project_id, inbox_id, contact_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(inbox_id), sqlc.arg(contact_id))
ON CONFLICT (organization_id, project_id) DO UPDATE
SET inbox_id = excluded.inbox_id, contact_id = excluded.contact_id, updated_at = now();

-- name: DeleteWorkOutageSetting :execrows
DELETE FROM work_outage_settings
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id);

-- name: GetWorkOutageMonitor :one
SELECT em.id, em.uuid, em.project_id, em.external_name, em.last_up, en.name AS environment_name
FROM work_environment_monitors em
JOIN work_project_environments en ON en.organization_id = em.organization_id AND en.id = em.environment_id
WHERE em.organization_id = sqlc.arg(organization_id) AND em.uuid = sqlc.arg(uuid);

-- name: GetOpenWorkOutage :one
SELECT id, conversation_id FROM work_monitor_outages
WHERE organization_id = sqlc.arg(organization_id) AND monitor_id = sqlc.arg(monitor_id) AND resolved_at IS NULL;

-- name: CreateWorkOutage :exec
INSERT INTO work_monitor_outages (organization_id, monitor_id, conversation_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(monitor_id), sqlc.arg(conversation_id));

-- name: ResolveWorkOutage :execrows
UPDATE work_monitor_outages SET resolved_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND resolved_at IS NULL;
