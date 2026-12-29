-- Requests for temporary access to a project (TMS-62).

-- name: CreateWorkAccessRequest :one
INSERT INTO work_access_requests (organization_id, project_uuid, project_id, user_id, role, duration_days, reason)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_uuid), sqlc.narg(project_id), sqlc.arg(user_id), sqlc.arg(role),
        sqlc.arg(duration_days), sqlc.arg(reason))
RETURNING *;

-- name: GetWorkAccessRequest :one
-- user_uuid is who asks. Nothing for a closed account: nobody decides on it.
SELECT sqlc.embed(r), u.uuid AS user_uuid
FROM work_access_requests r
JOIN users u ON u.id = r.user_id AND u.status = 'active' AND u.deleted_at IS NULL
WHERE r.organization_id = sqlc.arg(organization_id) AND r.uuid = sqlc.arg(uuid);

-- name: DecideWorkAccessRequest :one
-- No row: somebody else decided first.
UPDATE work_access_requests
SET status = sqlc.arg(status), decided_at = now(), decided_by = sqlc.arg(decided_by)::bigint,
    decision_reason = sqlc.narg(decision_reason), granted_role = sqlc.narg(granted_role), expires_at = sqlc.narg(expires_at)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND status = 'pending'
RETURNING *;

-- name: ListWorkAccessRequests :many
-- Newest first. With project_ids those of other people on these projects,
-- without them the user's own.
SELECT sqlc.embed(r), u.uuid AS user_uuid, u.name AS user_name, u.surname AS user_surname,
       COALESCE(p.key, '')::text AS project_key, COALESCE(p.name, '')::text AS project_name
FROM work_access_requests r
JOIN users u ON u.id = r.user_id AND u.status = 'active' AND u.deleted_at IS NULL
LEFT JOIN work_projects p ON p.organization_id = r.organization_id AND p.id = r.project_id
WHERE r.organization_id = sqlc.arg(organization_id)
  AND CASE WHEN sqlc.narg(project_ids)::bigint[] IS NULL THEN r.user_id = sqlc.arg(user_id)
           ELSE r.user_id <> sqlc.arg(user_id) AND r.project_id = ANY(sqlc.narg(project_ids)::bigint[]) END
  AND (sqlc.narg(status)::text IS NULL OR r.status = sqlc.narg(status)::text)
  AND (sqlc.narg(uuid)::uuid IS NULL OR r.uuid = sqlc.narg(uuid)::uuid)
ORDER BY r.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkAccessRequests :one
SELECT COUNT(*)::bigint
FROM work_access_requests r
JOIN users u ON u.id = r.user_id AND u.status = 'active' AND u.deleted_at IS NULL
WHERE r.organization_id = sqlc.arg(organization_id)
  AND CASE WHEN sqlc.narg(project_ids)::bigint[] IS NULL THEN r.user_id = sqlc.arg(user_id)
           ELSE r.user_id <> sqlc.arg(user_id) AND r.project_id = ANY(sqlc.narg(project_ids)::bigint[]) END
  AND (sqlc.narg(status)::text IS NULL OR r.status = sqlc.narg(status)::text);

-- name: WorkAccessRequestNotice :one
-- What the notifications about it say. No row without a project.
SELECT r.status, r.role, r.duration_days, r.reason, COALESCE(r.decision_reason, '')::text AS decision_reason,
       COALESCE(r.granted_role, '')::text AS granted_role, r.expires_at, r.user_id,
       TRIM(u.name || ' ' || u.surname)::text AS user_name,
       p.id AS project_id, p.name AS project_name, p.privacy, (p.archived_at IS NOT NULL)::boolean AS archived, o.timezone
FROM work_access_requests r
JOIN work_projects p ON p.organization_id = r.organization_id AND p.id = r.project_id
JOIN organizations o ON o.id = r.organization_id
JOIN users u ON u.id = r.user_id AND u.status = 'active' AND u.deleted_at IS NULL
WHERE r.organization_id = sqlc.arg(organization_id) AND r.uuid = sqlc.arg(uuid);

-- name: WorkProjectDeciders :many
-- Who may be told about a request on the project, nearest first: 1 managers of
-- the project, 2 those of its owner department or with a custom role there
-- that manages members, 3 owners of the organization. These are candidates;
-- authz has the last word (a private project pauses tier 2).
WITH given AS (
    SELECT (CASE w.object_type WHEN 'project' THEN 1 ELSE 2 END)::int AS tier, w.subject_type, w.subject_id
    FROM work_projects p
    JOIN work_relation_tuples w ON w.organization_id = p.organization_id
     AND ((w.object_type = 'project' AND w.object_id = p.id) OR (w.object_type = 'department' AND w.object_id = p.owner_department_id))
    LEFT JOIN work_roles r ON r.organization_id = w.organization_id AND r.id = w.role_id
    WHERE p.organization_id = sqlc.arg(organization_id) AND p.id = sqlc.arg(project_id)
      AND (w.relation = 'manager' OR 'manage_members' = ANY (r.permissions))
      AND (w.expires_at IS NULL OR (w.starts_at <= now() AND w.expires_at > now()))
), people AS (
    SELECT g.tier, g.subject_id AS user_id FROM given g WHERE g.subject_type = 'user'
    UNION
    SELECT g.tier, tm.user_id FROM given g
    JOIN team_members tm ON tm.organization_id = sqlc.arg(organization_id) AND tm.team_id = g.subject_id
    WHERE g.subject_type = 'team'
    UNION
    SELECT g.tier, dm.user_id FROM given g
    JOIN department_members dm ON dm.organization_id = sqlc.arg(organization_id) AND dm.department_id = g.subject_id
    WHERE g.subject_type = 'department'
    UNION
    SELECT g.tier, tm.user_id FROM given g
    JOIN teams t ON t.organization_id = sqlc.arg(organization_id) AND t.department_id = g.subject_id
    JOIN team_members tm ON tm.organization_id = t.organization_id AND tm.team_id = t.id
    WHERE g.subject_type = 'department'
    UNION
    SELECT 3, om.user_id FROM organization_members om
    JOIN organization_member_roles mr ON mr.organization_id = om.organization_id AND mr.member_id = om.id
    JOIN roles r ON r.id = mr.role_id AND r.slug = 'owner' AND r.scope = 'tenant' AND r.organization_id IS NULL
    WHERE om.organization_id = sqlc.arg(organization_id)
)
SELECT people.tier::int AS tier, people.user_id::bigint AS user_id
FROM people JOIN users u ON u.id = people.user_id AND u.status = 'active' AND u.deleted_at IS NULL
ORDER BY tier, user_id;
