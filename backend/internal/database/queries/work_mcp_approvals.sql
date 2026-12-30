-- Approvals of MCP tool calls, given in the panel (TMS-66, TMS-70). Every
-- question is bound to the organization, the person and the token family of
-- the connection; times are on the database clock.

-- name: ExpireWorkMCPApprovals :exec
-- Pending requests nobody decided on in time; they would block a new one.
UPDATE work_mcp_approvals SET status = 'expired'
WHERE organization_id = sqlc.arg(organization_id) AND requested_by = sqlc.arg(requested_by)
  AND status = 'pending' AND expires_at <= now();

-- name: CreateWorkMCPApproval :one
-- No row: the same request is already pending.
INSERT INTO work_mcp_approvals (organization_id, kind, project_id, tool, arguments_hash, arguments, requested_by, token_family, grant_uuid, expires_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(kind), sqlc.narg(project_id), sqlc.arg(tool), sqlc.arg(arguments_hash), sqlc.arg(arguments),
        sqlc.arg(requested_by), sqlc.arg(token_family), sqlc.arg(grant_uuid), now() + make_interval(hours => sqlc.arg(pending_hours)::int))
ON CONFLICT (organization_id, requested_by, kind, COALESCE(project_id, 0), tool, arguments_hash, token_family) WHERE status = 'pending' DO NOTHING
RETURNING *;

-- name: GetPendingWorkMCPApproval :one
SELECT * FROM work_mcp_approvals
WHERE organization_id = sqlc.arg(organization_id) AND requested_by = sqlc.arg(requested_by) AND kind = sqlc.arg(kind)
  AND project_id IS NOT DISTINCT FROM sqlc.narg(project_id)::bigint AND tool = sqlc.arg(tool)
  AND arguments_hash = sqlc.arg(arguments_hash) AND token_family = sqlc.arg(token_family) AND status = 'pending';

-- name: UseWorkMCPApproval :one
-- Takes one approved, unexpired approval of exactly this call: a sensitive
-- tool runs once per approval. No row: there is none.
UPDATE work_mcp_approvals SET status = 'used', used_at = now()
WHERE id = (
    SELECT a.id FROM work_mcp_approvals a
    WHERE a.organization_id = sqlc.arg(organization_id) AND a.requested_by = sqlc.arg(requested_by) AND a.kind = 'sensitive_tool'
      AND a.project_id IS NOT DISTINCT FROM sqlc.narg(project_id)::bigint AND a.tool = sqlc.arg(tool)
      AND a.arguments_hash = sqlc.arg(arguments_hash) AND a.token_family = sqlc.arg(token_family)
      AND a.status = 'approved' AND a.expires_at > now()
    ORDER BY a.id LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: WorkMCPPrivateAccess :one
-- The approved private project access of this connection that is still open.
SELECT a.uuid, a.expires_at FROM work_mcp_approvals a
WHERE a.organization_id = sqlc.arg(organization_id) AND a.requested_by = sqlc.arg(requested_by) AND a.kind = 'private_project'
  AND a.project_id = sqlc.arg(project_id) AND a.token_family = sqlc.arg(token_family)
  AND a.status = 'approved' AND a.expires_at > now()
ORDER BY a.expires_at DESC LIMIT 1;

-- name: ListWorkMCPApprovals :many
-- The user's own requests, newest first; with uuid that one. The status
-- reads expired once the time is over.
SELECT sqlc.embed(a),
       (CASE WHEN a.status IN ('pending', 'approved') AND a.expires_at <= now() THEN 'expired' ELSE a.status END)::text AS state,
       p.uuid AS project_uuid, COALESCE(p.key, '')::text AS project_key, COALESCE(p.name, '')::text AS project_name,
       COALESCE(c.client_name, '')::text AS client_name
FROM work_mcp_approvals a
LEFT JOIN work_projects p ON p.organization_id = a.organization_id AND p.id = a.project_id
LEFT JOIN mcp_oauth_grants g ON g.uuid = a.grant_uuid
LEFT JOIN mcp_oauth_clients c ON c.client_id = g.client_id
WHERE a.organization_id = sqlc.arg(organization_id) AND a.requested_by = sqlc.arg(requested_by)
  AND (sqlc.narg(uuid)::uuid IS NULL OR a.uuid = sqlc.narg(uuid)::uuid)
  AND (sqlc.narg(state)::text IS NULL
       OR (CASE WHEN a.status IN ('pending', 'approved') AND a.expires_at <= now() THEN 'expired' ELSE a.status END) = sqlc.narg(state)::text)
ORDER BY a.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkMCPApprovals :one
SELECT COUNT(*)::bigint FROM work_mcp_approvals a
WHERE a.organization_id = sqlc.arg(organization_id) AND a.requested_by = sqlc.arg(requested_by)
  AND (sqlc.narg(state)::text IS NULL
       OR (CASE WHEN a.status IN ('pending', 'approved') AND a.expires_at <= now() THEN 'expired' ELSE a.status END) = sqlc.narg(state)::text);

-- name: DecideWorkMCPApproval :one
-- An approval lasts one hour from now. No row: it was decided already or
-- its time is over.
UPDATE work_mcp_approvals
SET status = sqlc.arg(status), decided_at = now(), decided_by = sqlc.arg(decided_by)::bigint, decision_reason = sqlc.narg(decision_reason),
    expires_at = CASE WHEN sqlc.arg(status) = 'approved' THEN now() + INTERVAL '1 hour' ELSE expires_at END
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND status = 'pending' AND expires_at > now()
RETURNING *;

-- name: WorkMCPObjectProject :one
-- The project a work object stands in (TMS-67): an MCP tool checks the user's
-- relation on it before it calls the route. No row: the object is not in the
-- organization. 0: it stands outside projects (a personal note, the wiki or
-- channel of a department or team, a goal of the organization or a department).
SELECT o.project_id FROM (
    SELECT t.project_id::bigint AS project_id FROM work_tasks t
    WHERE sqlc.arg(kind)::text = 'task' AND t.organization_id = sqlc.arg(organization_id) AND t.uuid = sqlc.arg(uuid) AND t.deleted_at IS NULL
    UNION ALL
    SELECT s.project_id FROM work_sprints s
    WHERE sqlc.arg(kind)::text = 'sprint' AND s.organization_id = sqlc.arg(organization_id) AND s.uuid = sqlc.arg(uuid)
    UNION ALL
    SELECT m.project_id FROM work_milestones m
    WHERE sqlc.arg(kind)::text = 'milestone' AND m.organization_id = sqlc.arg(organization_id) AND m.uuid = sqlc.arg(uuid)
    UNION ALL
    SELECT COALESCE(g.project_id, 0) FROM work_goals g
    WHERE sqlc.arg(kind)::text = 'goal' AND g.organization_id = sqlc.arg(organization_id) AND g.uuid = sqlc.arg(uuid)
    UNION ALL
    SELECT COALESCE(p.project_id, 0) FROM work_pages p
    WHERE sqlc.arg(kind)::text = 'page' AND p.organization_id = sqlc.arg(organization_id) AND p.uuid = sqlc.arg(uuid)
    UNION ALL
    SELECT COALESCE(c.project_id, 0) FROM work_channels c
    JOIN internal_threads th ON th.organization_id = c.organization_id AND th.id = c.thread_id AND th.kind = 'channel'
    WHERE sqlc.arg(kind)::text = 'channel' AND c.organization_id = sqlc.arg(organization_id) AND th.uuid = sqlc.arg(uuid)
    UNION ALL
    SELECT r.project_id FROM work_requests r
    JOIN conversations cv ON cv.organization_id = r.organization_id AND cv.id = r.conversation_id
    WHERE sqlc.arg(kind)::text = 'request' AND r.organization_id = sqlc.arg(organization_id) AND cv.uuid = sqlc.arg(uuid)
    UNION ALL
    SELECT COALESCE(a.project_id, 0) FROM work_access_requests a
    WHERE sqlc.arg(kind)::text = 'access_request' AND a.organization_id = sqlc.arg(organization_id) AND a.uuid = sqlc.arg(uuid)
) o
LIMIT 1;

