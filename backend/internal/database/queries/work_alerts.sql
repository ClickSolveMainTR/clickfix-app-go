-- Alarms about suspicious access from the audit log (TMS-86).

-- name: WorkAlertsBehind :many
-- Platform-wide worker: the organizations whose log has records it has not read.
SELECT h.organization_id FROM work_audit_heads h
JOIN organizations o ON o.id = h.organization_id
LEFT JOIN work_alert_cursors c ON c.organization_id = h.organization_id
WHERE h.seq > COALESCE(c.seq, 0)
ORDER BY h.organization_id;

-- name: LockWorkAlertCursor :one
-- One worker at a time reads the log of an organization. No row: it was deleted.
INSERT INTO work_alert_cursors (organization_id, seq)
SELECT o.id, 0 FROM organizations o WHERE o.id = sqlc.arg(organization_id) FOR KEY SHARE
ON CONFLICT (organization_id) DO UPDATE SET seq = work_alert_cursors.seq
RETURNING seq;

-- name: SetWorkAlertCursor :exec
UPDATE work_alert_cursors SET seq = sqlc.arg(seq) WHERE organization_id = sqlc.arg(organization_id);

-- name: RewindWorkAlertCursor :execrows
-- Back to the end of a log that became shorter, so what is written from now on
-- is read. No row: it did not.
UPDATE work_alert_cursors c SET seq = COALESCE((SELECT h.seq FROM work_audit_heads h WHERE h.organization_id = c.organization_id), 0)
WHERE c.organization_id = sqlc.arg(organization_id)
  AND c.seq > COALESCE((SELECT h.seq FROM work_audit_heads h WHERE h.organization_id = c.organization_id), 0);

-- name: WorkAlertUpTo :one
-- The last record of the next batch; the cursor itself when there is none.
SELECT COALESCE(max(e.seq), sqlc.arg(after_seq)::bigint)::bigint FROM work_audit_events e
WHERE e.organization_id = sqlc.arg(organization_id)
  AND e.seq > sqlc.arg(after_seq)::bigint AND e.seq <= sqlc.arg(after_seq)::bigint + sqlc.arg(batch)::bigint;

-- name: WorkAlertEvents :many
-- The records a rule counts, of everybody with a new one (after_seq < seq <=
-- upto_seq), as far back as the window reaches. Deleting a task counts the
-- tasks below it too.
WITH fresh AS (
    SELECT f.actor_type, f.actor_id, min(f.created_at) AS since FROM work_audit_events f
    WHERE f.organization_id = sqlc.arg(organization_id) AND f.seq > sqlc.arg(after_seq)::bigint AND f.seq <= sqlc.arg(upto_seq)::bigint
      AND f.action = ANY(sqlc.arg(actions)::text[]) AND f.actor_type <> 'system'
    GROUP BY f.actor_type, f.actor_id
)
SELECT e.seq, e.created_at, e.actor_type, e.actor_id::bigint AS actor_id,
       (CASE WHEN e.action = 'work.tasks.deleted' THEN GREATEST(COALESCE((e.payload ->> 'tasks')::bigint, 1), 1) ELSE 1 END)::bigint AS weight
FROM work_audit_events e
JOIN fresh ON fresh.actor_type = e.actor_type AND fresh.actor_id = e.actor_id
WHERE e.organization_id = sqlc.arg(organization_id) AND e.seq <= sqlc.arg(upto_seq)::bigint
  AND e.action = ANY(sqlc.arg(actions)::text[])
  AND e.created_at > fresh.since - make_interval(mins => sqlc.arg(window_minutes)::int)
ORDER BY e.seq;

-- name: LatestWorkAlert :one
-- The last alarm of a rule about somebody; about nobody for broken_chain.
SELECT * FROM work_alerts
WHERE organization_id = sqlc.arg(organization_id) AND rule = sqlc.arg(rule)
  AND actor_type IS NOT DISTINCT FROM sqlc.narg(actor_type)::text AND actor_id IS NOT DISTINCT FROM sqlc.narg(actor_id)::bigint
ORDER BY id DESC LIMIT 1
FOR UPDATE;

-- name: CreateWorkAlert :one
INSERT INTO work_alerts (organization_id, rule, actor_type, actor_id, first_seq, last_seq, first_at, last_at, event_count, broken_seq)
VALUES (sqlc.arg(organization_id), sqlc.arg(rule), sqlc.narg(actor_type), sqlc.narg(actor_id), sqlc.narg(first_seq), sqlc.narg(last_seq),
        sqlc.narg(first_at), sqlc.narg(last_at), sqlc.arg(event_count), sqlc.narg(broken_seq))
RETURNING *;

-- name: ExtendWorkAlert :exec
UPDATE work_alerts SET last_seq = sqlc.arg(last_seq)::bigint, last_at = sqlc.arg(last_at)::timestamptz, event_count = sqlc.arg(event_count)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: WorkAlertChains :many
-- Platform-wide worker: every log there is, also one whose head is gone.
SELECT o.id FROM organizations o
WHERE EXISTS (SELECT 1 FROM work_audit_heads h WHERE h.organization_id = o.id)
   OR EXISTS (SELECT 1 FROM work_alert_cursors c WHERE c.organization_id = o.id)
ORDER BY o.id;

-- name: WorkAlertBrokenSeq :one
-- Where the chain of an organization does not hold; 0 when it is intact. A log
-- shorter than what the job has already read is broken at its end, even when
-- the head was removed or rewritten with the records.
SELECT COALESCE(
    work_audit_broken_seq(sqlc.arg(organization_id)),
    (SELECT COALESCE(h.seq, 0) + 1 FROM work_alert_cursors c LEFT JOIN work_audit_heads h ON h.organization_id = c.organization_id
     WHERE c.organization_id = sqlc.arg(organization_id) AND c.seq > COALESCE(h.seq, 0)),
    0)::bigint;

-- name: ListWorkAlerts :many
-- Newest first. The name is that of the account now; who left and was
-- anonymized since (TMS-83) shows none.
SELECT a.uuid, a.rule, a.actor_type, a.first_seq, a.last_seq, a.first_at, a.last_at, a.event_count, a.broken_seq, a.created_at, a.acknowledged_at,
       u.uuid AS user_uuid, p.uuid AS account_uuid,
       (CASE WHEN d.user_id IS NULL THEN COALESCE(u.email, '') ELSE '' END)::text AS actor_email,
       (CASE WHEN d.user_id IS NULL THEN COALESCE(u.name, '') ELSE 'Silinmiş kullanıcı' END)::text AS actor_name,
       (CASE WHEN d.user_id IS NULL THEN COALESCE(u.surname, '') ELSE '' END)::text AS actor_surname,
       k.uuid AS acknowledger_uuid, COALESCE(k.name, '')::text AS acknowledger_name, COALESCE(k.surname, '')::text AS acknowledger_surname
FROM work_alerts a
LEFT JOIN users u ON a.actor_type = 'user' AND u.id = a.actor_id
LEFT JOIN work_departures d ON d.organization_id = a.organization_id AND d.user_id = u.id AND d.anonymized_at >= a.last_at
LEFT JOIN work_portal_accounts p ON a.actor_type = 'customer' AND p.id = a.actor_id AND p.organization_id = a.organization_id
LEFT JOIN users k ON k.id = a.acknowledged_by
WHERE a.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(acknowledged)::boolean IS NULL OR (a.acknowledged_at IS NOT NULL) = sqlc.narg(acknowledged)::boolean)
  AND (sqlc.narg(uuid)::uuid IS NULL OR a.uuid = sqlc.narg(uuid)::uuid)
ORDER BY a.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkAlerts :one
SELECT count(*)::bigint FROM work_alerts a
WHERE a.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(acknowledged)::boolean IS NULL OR (a.acknowledged_at IS NOT NULL) = sqlc.narg(acknowledged)::boolean);

-- name: AcknowledgeWorkAlert :one
-- No row: unknown, or acknowledged before.
UPDATE work_alerts SET acknowledged_at = now(), acknowledged_by = sqlc.arg(user_id)::bigint
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid) AND acknowledged_at IS NULL
RETURNING *;

-- name: ListWorkAlertRules :many
SELECT * FROM work_alert_rules WHERE organization_id = sqlc.arg(organization_id);

-- name: SetWorkAlertRule :execrows
-- No row changes when the rule is like that already.
INSERT INTO work_alert_rules (organization_id, rule, enabled, threshold, window_minutes)
VALUES (sqlc.arg(organization_id), sqlc.arg(rule), sqlc.arg(enabled), sqlc.arg(threshold), sqlc.arg(window_minutes))
ON CONFLICT (organization_id, rule) DO UPDATE
SET enabled = excluded.enabled, threshold = excluded.threshold, window_minutes = excluded.window_minutes
WHERE (work_alert_rules.enabled, work_alert_rules.threshold, work_alert_rules.window_minutes)
   IS DISTINCT FROM (excluded.enabled, excluded.threshold, excluded.window_minutes);

-- name: WorkAlertNotice :one
-- What the notification about an alarm says.
SELECT a.rule, a.event_count, a.last_at, a.created_at, o.timezone, u.id AS user_id, TRIM(COALESCE(u.name || ' ' || u.surname, ''))::text AS user_name
FROM work_alerts a
JOIN organizations o ON o.id = a.organization_id
LEFT JOIN users u ON a.actor_type = 'user' AND u.id = a.actor_id
WHERE a.organization_id = sqlc.arg(organization_id) AND a.uuid = sqlc.arg(uuid);

-- name: WorkAuditReaderIDs :many
-- The active members who may read the audit log: tenant.work.admin and
-- tenant.audit.read.
SELECT om.user_id
FROM organization_members om
JOIN organization_member_roles mr ON mr.organization_id = om.organization_id AND mr.member_id = om.id
JOIN role_permissions rp ON rp.role_id = mr.role_id
JOIN permissions p ON p.id = rp.permission_id AND p.slug IN ('tenant.work.admin', 'tenant.audit.read')
JOIN users u ON u.id = om.user_id AND u.status = 'active' AND u.deleted_at IS NULL
WHERE om.organization_id = sqlc.arg(organization_id)
GROUP BY om.user_id
HAVING count(DISTINCT p.slug) = 2
ORDER BY om.user_id;
