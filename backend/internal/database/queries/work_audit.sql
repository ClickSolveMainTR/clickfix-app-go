-- Append-only audit log of work management (TMS-11). The insert trigger sets
-- seq, created_at and the hashes; the empty values here are placeholders.

-- name: InsertWorkAuditEvent :exec
-- What a person does with break-glass access open names it (TMS-13), except the
-- records about that access itself.
INSERT INTO work_audit_events (
    organization_id, seq, created_at, actor_type, actor_id, impersonator_user_uuid, via_support,
    client, request_id, action, resource, resource_uuid, payload, prev_hash, hash
) VALUES (
    sqlc.arg(organization_id), 0, now(), sqlc.arg(actor_type), sqlc.narg(actor_id), sqlc.narg(impersonator_user_uuid), sqlc.arg(via_support),
    sqlc.arg(client), sqlc.arg(request_id), sqlc.arg(action), sqlc.arg(resource), sqlc.narg(resource_uuid),
    sqlc.arg(payload)::jsonb || COALESCE((
        SELECT jsonb_build_object('break_glass_uuid', b.uuid) FROM work_break_glass b
        WHERE b.organization_id = sqlc.arg(organization_id) AND sqlc.arg(actor_type)::text = 'user' AND b.user_id = sqlc.narg(actor_id)::bigint
          AND b.revoked_at IS NULL AND b.expires_at > now() AND b.uuid IS DISTINCT FROM sqlc.narg(resource_uuid)::uuid
        LIMIT 1), '{}'), '', ''
);

-- name: ListWorkAuditEvents :many
-- CountWorkAuditEvents has the same filters. hide_reads leaves out the records
-- about reading the log itself.
SELECT e.uuid, e.seq, e.created_at, e.actor_type, e.impersonator_user_uuid, e.via_support, e.client, e.request_id,
       e.action, e.resource, e.resource_uuid, e.payload, e.hash,
       u.uuid AS user_uuid, a.uuid AS account_uuid,
       COALESCE(u.email, '')::text AS actor_email, COALESCE(u.name, '')::text AS actor_name, COALESCE(u.surname, '')::text AS actor_surname
FROM work_audit_events e
LEFT JOIN users u ON e.actor_type = 'user' AND u.id = e.actor_id
LEFT JOIN work_portal_accounts a ON e.actor_type = 'customer' AND a.id = e.actor_id AND a.organization_id = e.organization_id
WHERE e.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(max_seq)::bigint IS NULL OR e.seq <= sqlc.narg(max_seq)::bigint)
  AND (sqlc.narg(actors)::uuid[] IS NULL OR (e.actor_type = 'user' AND e.actor_id IN (SELECT f.id FROM users f WHERE f.uuid = ANY(sqlc.narg(actors)::uuid[]))))
  AND (sqlc.narg(resources)::text[] IS NULL OR e.resource = ANY(sqlc.narg(resources)::text[]))
  AND (sqlc.narg(actions)::text[] IS NULL OR e.action = ANY(sqlc.narg(actions)::text[]))
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR e.created_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR e.created_at < sqlc.narg(to_at)::timestamptz)
  AND (NOT sqlc.arg(hide_reads)::boolean OR e.resource <> 'work.audit')
ORDER BY e.seq DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkAuditEvents :one
SELECT count(*)::bigint FROM work_audit_events e
WHERE e.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(max_seq)::bigint IS NULL OR e.seq <= sqlc.narg(max_seq)::bigint)
  AND (sqlc.narg(actors)::uuid[] IS NULL OR (e.actor_type = 'user' AND e.actor_id IN (SELECT f.id FROM users f WHERE f.uuid = ANY(sqlc.narg(actors)::uuid[]))))
  AND (sqlc.narg(resources)::text[] IS NULL OR e.resource = ANY(sqlc.narg(resources)::text[]))
  AND (sqlc.narg(actions)::text[] IS NULL OR e.action = ANY(sqlc.narg(actions)::text[]))
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR e.created_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR e.created_at < sqlc.narg(to_at)::timestamptz)
  AND (NOT sqlc.arg(hide_reads)::boolean OR e.resource <> 'work.audit');

-- name: ListWorkAuditFacets :many
-- Distinct resource / action pairs of the organization (filter options).
SELECT DISTINCT e.resource, e.action
FROM work_audit_events e
WHERE e.organization_id = sqlc.arg(organization_id)
ORDER BY e.resource, e.action;

-- name: VerifyWorkAudit :one
-- One statement, so all three values see the same rows. broken_seq is 0 when
-- the chain is intact.
SELECT (SELECT count(*) FROM work_audit_events e WHERE e.organization_id = sqlc.arg(organization_id))::bigint AS checked,
       COALESCE((SELECT h.seq FROM work_audit_heads h WHERE h.organization_id = sqlc.arg(organization_id)), 0)::bigint AS head_seq,
       COALESCE(work_audit_broken_seq(sqlc.arg(organization_id)), 0)::bigint AS broken_seq;

-- name: ListWorkTaskActivity :many
-- What happened to one task (TMS-29), newest first. Without show_project,
-- records that tell about other tasks of the project are left out.
SELECT e.uuid, e.created_at, e.action, COALESCE(e.payload -> 'changed_fields', '[]')::jsonb AS changed_fields,
       u.uuid AS actor_uuid, u.name AS actor_name, u.surname AS actor_surname
FROM work_audit_events e
LEFT JOIN users u ON e.actor_type = 'user' AND u.id = e.actor_id
WHERE e.organization_id = sqlc.arg(organization_id) AND e.resource = 'work.tasks' AND e.resource_uuid = sqlc.arg(task_uuid)::uuid
  AND (sqlc.arg(show_project)::boolean OR (
      e.action NOT IN ('work.tasks.dependency_added', 'work.tasks.dependency_removed')
      AND COALESCE(e.payload -> 'changed_fields', '[]') <> '["parent"]'))
ORDER BY e.seq DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkTaskActivity :one
SELECT count(*)::bigint FROM work_audit_events e
WHERE e.organization_id = sqlc.arg(organization_id) AND e.resource = 'work.tasks' AND e.resource_uuid = sqlc.arg(task_uuid)::uuid
  AND (sqlc.arg(show_project)::boolean OR (
      e.action NOT IN ('work.tasks.dependency_added', 'work.tasks.dependency_removed')
      AND COALESCE(e.payload -> 'changed_fields', '[]') <> '["parent"]'));
