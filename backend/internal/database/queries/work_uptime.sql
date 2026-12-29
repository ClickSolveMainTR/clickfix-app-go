-- Uptime Kuma receiver (TMS-58). Every query is scoped by organization_id
-- except the webhook lookup, where the uuid and its secret identify the caller.

-- name: GetWorkUptimeWebhook :one
SELECT * FROM work_uptime_webhooks
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id);

-- name: PutWorkUptimeWebhook :one
-- A new secret gets a new address, so the old one stops working.
INSERT INTO work_uptime_webhooks (organization_id, project_id, secret_hash)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(secret_hash))
ON CONFLICT (organization_id, project_id) DO UPDATE
SET secret_hash = excluded.secret_hash, uuid = gen_random_uuid(), last_delivery_at = NULL, created_at = now()
RETURNING *;

-- name: DeleteWorkUptimeWebhook :execrows
DELETE FROM work_uptime_webhooks
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id);

-- name: GetWorkUptimeWebhookForDelivery :one
SELECT * FROM work_uptime_webhooks WHERE uuid = sqlc.arg(uuid);

-- name: TouchWorkUptimeDelivery :exec
UPDATE work_uptime_webhooks SET last_delivery_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: GetWorkKumaMonitor :one
SELECT id, uuid, last_up, last_checked_at FROM work_environment_monitors
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
  AND provider = 'uptime_kuma' AND lower(external_name) = lower(sqlc.arg(name)::text);

-- name: SetWorkMonitorState :exec
UPDATE work_environment_monitors SET last_up = sqlc.arg(up), last_checked_at = sqlc.arg(checked_at)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: CreateWorkMonitorEvent :exec
INSERT INTO work_monitor_events (organization_id, monitor_id, up, message, occurred_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(monitor_id), sqlc.arg(up), sqlc.arg(message), sqlc.arg(occurred_at));

-- name: PruneWorkMonitorEvents :exec
-- A monitor keeps its latest 500 changes.
DELETE FROM work_monitor_events AS old
WHERE old.organization_id = sqlc.arg(organization_id) AND old.id IN (
    SELECT e.id FROM work_monitor_events e
    WHERE e.organization_id = sqlc.arg(organization_id) AND e.monitor_id = sqlc.arg(monitor_id)
    ORDER BY e.occurred_at DESC, e.id DESC OFFSET 500
);

-- name: ListWorkMonitorEvents :many
SELECT ev.uuid, ev.up, ev.message, ev.occurred_at, em.uuid AS monitor_uuid, em.external_name, en.uuid AS environment_uuid
FROM work_monitor_events ev
JOIN work_environment_monitors em ON em.organization_id = ev.organization_id AND em.id = ev.monitor_id
JOIN work_project_environments en ON en.organization_id = em.organization_id AND en.id = em.environment_id
WHERE ev.organization_id = sqlc.arg(organization_id) AND em.project_id = sqlc.arg(project_id)
ORDER BY ev.occurred_at DESC, ev.id DESC
LIMIT 50;
