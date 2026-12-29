-- Custom roles of departments (TMS-9). Every query is scoped by organization_id.

-- name: CreateWorkRole :one
INSERT INTO work_roles (organization_id, department_id, name, description, permissions, created_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(department_id), sqlc.arg(name), sqlc.arg(description), sqlc.arg(permissions)::text[], sqlc.arg(created_by))
RETURNING *;

-- name: GetWorkRole :one
SELECT * FROM work_roles WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: LockWorkRole :one
-- Waits for grants of the role that are being written, see ShareWorkRole.
SELECT * FROM work_roles WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid) FOR UPDATE;

-- name: ShareWorkRole :one
-- Keeps the permissions as they are until the role is given.
SELECT * FROM work_roles WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid) FOR SHARE;

-- name: UpdateWorkRole :one
UPDATE work_roles
SET name = sqlc.arg(name), description = sqlc.arg(description), permissions = sqlc.arg(permissions)::text[], version = version + 1
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: DeleteWorkRole :exec
DELETE FROM work_roles WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: ViewWorkRole :one
SELECT r.uuid, r.name, r.description, r.permissions, r.version, r.created_at, r.updated_at, d.uuid AS department_uuid,
       (SELECT COUNT(*) FROM work_relation_tuples w
        WHERE w.organization_id = r.organization_id AND w.role_id = r.id
          AND (w.expires_at IS NULL OR w.expires_at > now()))::bigint AS assignment_count
FROM work_roles r JOIN departments d ON d.organization_id = r.organization_id AND d.id = r.department_id
WHERE r.organization_id = sqlc.arg(organization_id) AND r.id = sqlc.arg(id);

-- name: ListWorkRoles :many
SELECT r.uuid, r.name, r.description, r.permissions, r.version, r.created_at, r.updated_at, d.uuid AS department_uuid,
       (SELECT COUNT(*) FROM work_relation_tuples w
        WHERE w.organization_id = r.organization_id AND w.role_id = r.id
          AND (w.expires_at IS NULL OR w.expires_at > now()))::bigint AS assignment_count
FROM work_roles r JOIN departments d ON d.organization_id = r.organization_id AND d.id = r.department_id
WHERE r.organization_id = sqlc.arg(organization_id) AND r.department_id = sqlc.arg(department_id)
ORDER BY lower(r.name), r.id
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkRoles :one
SELECT COUNT(*)::bigint FROM work_roles
WHERE organization_id = sqlc.arg(organization_id) AND department_id = sqlc.arg(department_id);

-- name: WorkRoleObjects :many
-- Where the role is given, now or once it starts.
SELECT DISTINCT object_type, object_id FROM work_relation_tuples
WHERE organization_id = sqlc.arg(organization_id) AND role_id = sqlc.arg(role_id)::bigint
  AND (expires_at IS NULL OR expires_at > now());

-- name: WorkTeamInDepartment :one
SELECT EXISTS (
    SELECT 1 FROM teams
    WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(team_id) AND department_id = sqlc.arg(department_id)::bigint
)::boolean;
