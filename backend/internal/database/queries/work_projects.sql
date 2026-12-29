-- Projects of the work management module (TMS-20).

-- name: CreateWorkProject :one
INSERT INTO work_projects (organization_id, owner_department_id, key, name, description, privacy, label_required, ai_enabled, created_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(owner_department_id), sqlc.arg(key), sqlc.arg(name),
        sqlc.arg(description), sqlc.arg(privacy), sqlc.arg(label_required), sqlc.narg(ai_enabled), sqlc.narg(created_by))
RETURNING *;

-- name: GetWorkProjectByUUID :one
SELECT * FROM work_projects
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: SetWorkProjectArchived :one
UPDATE work_projects
SET archived_at = CASE WHEN sqlc.arg(archived)::boolean THEN now() END, version = version + 1
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id)
  AND (archived_at IS NOT NULL) <> sqlc.arg(archived)::boolean
RETURNING *;

-- name: SetWorkProjectMember :exec
-- Without starts_at and expires_at the membership is permanent.
INSERT INTO work_project_members (organization_id, project_id, user_id, role, added_by, starts_at, expires_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(user_id), sqlc.arg(role), sqlc.narg(added_by),
        sqlc.narg(starts_at), sqlc.narg(expires_at))
ON CONFLICT (organization_id, project_id, user_id) DO UPDATE
    SET role = EXCLUDED.role, starts_at = EXCLUDED.starts_at, expires_at = EXCLUDED.expires_at;

-- name: RemoveWorkProjectMember :execrows
DELETE FROM work_project_members
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND user_id = sqlc.arg(user_id);

-- name: GetWorkProjectMember :one
SELECT role, starts_at, expires_at FROM work_project_members
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND user_id = sqlc.arg(user_id);

-- name: ListWorkProjects :many
-- ids are the projects the caller may see (authz ListObjects).
SELECT p.id, p.uuid, p.key, p.name, p.description, p.privacy, p.label_required, p.estimation_measure,
       COALESCE(p.estimation_measure, ds.estimation_measure, 'none')::text AS effective_estimation_measure, p.version, p.archived_at, p.created_at, p.updated_at, p.ai_enabled,
       d.uuid AS department_uuid, d.name AS department_name, d.color AS department_color
FROM work_projects p
JOIN departments d ON d.organization_id = p.organization_id AND d.id = p.owner_department_id
LEFT JOIN work_department_settings ds
       ON ds.organization_id = p.organization_id AND ds.department_id = p.owner_department_id
WHERE p.organization_id = sqlc.arg(organization_id) AND p.id = ANY(sqlc.arg(ids)::bigint[])
  AND (p.archived_at IS NOT NULL) = sqlc.arg(archived)::boolean
  AND (sqlc.arg(search)::text = '' OR strpos(lower(p.name), lower(sqlc.arg(search)::text)) > 0 OR strpos(p.key, upper(sqlc.arg(search)::text)) > 0)
  AND (sqlc.narg(department)::uuid IS NULL OR d.uuid = sqlc.narg(department)::uuid)
ORDER BY lower(p.name), p.id
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkProjects :one
SELECT COUNT(*)::bigint
FROM work_projects p
JOIN departments d ON d.organization_id = p.organization_id AND d.id = p.owner_department_id
WHERE p.organization_id = sqlc.arg(organization_id) AND p.id = ANY(sqlc.arg(ids)::bigint[])
  AND (p.archived_at IS NOT NULL) = sqlc.arg(archived)::boolean
  AND (sqlc.arg(search)::text = '' OR strpos(lower(p.name), lower(sqlc.arg(search)::text)) > 0 OR strpos(p.key, upper(sqlc.arg(search)::text)) > 0)
  AND (sqlc.narg(department)::uuid IS NULL OR d.uuid = sqlc.narg(department)::uuid);

-- name: LockWorkProject :one
-- Serializes changes of one project until the transaction ends.
SELECT * FROM work_projects
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id)
FOR UPDATE;

-- name: UpdateWorkProject :exec
UPDATE work_projects
SET owner_department_id = sqlc.arg(owner_department_id), key = sqlc.arg(key), name = sqlc.arg(name),
    description = sqlc.arg(description), privacy = sqlc.arg(privacy), label_required = sqlc.arg(label_required),
    estimation_measure = sqlc.narg(estimation_measure), ai_enabled = sqlc.narg(ai_enabled), version = version + 1
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: TouchWorkProject :exec
-- A change of members, departments or environments is a new project version.
UPDATE work_projects SET version = version + 1
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: ListWorkProjectMembers :many
-- Temporary members are listed until they expire, also before they start.
SELECT u.uuid, u.email, u.name, u.surname, u.status, m.role, m.created_at, m.starts_at, m.expires_at
FROM work_project_members m
JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL
WHERE m.organization_id = sqlc.arg(organization_id) AND m.project_id = sqlc.arg(project_id)
  AND (m.expires_at IS NULL OR m.expires_at > now())
ORDER BY lower(u.name), lower(u.surname), u.id
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkProjectMembers :one
SELECT COUNT(*)::bigint FROM work_project_members m
JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL
WHERE m.organization_id = sqlc.arg(organization_id) AND m.project_id = sqlc.arg(project_id)
  AND (m.expires_at IS NULL OR m.expires_at > now());

-- name: CountOtherWorkProjectManagers :one
-- Permanent managers only: a temporary one leaves the project without any.
SELECT COUNT(*)::bigint FROM work_project_members m
JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL
WHERE m.organization_id = sqlc.arg(organization_id) AND m.project_id = sqlc.arg(project_id)
  AND m.role = 'manager' AND m.expires_at IS NULL AND m.user_id <> sqlc.arg(user_id);

-- name: WorkProjectsWithExpiredMembers :many
-- Platform-wide worker (TMS-12).
SELECT DISTINCT organization_id, project_id FROM work_project_members
WHERE expires_at <= now()
ORDER BY organization_id, project_id;

-- name: WorkExpireProjectMembers :many
-- Lock the project first, as every other change of its members does.
WITH gone AS (
    DELETE FROM work_project_members m
    WHERE m.organization_id = sqlc.arg(organization_id) AND m.project_id = sqlc.arg(project_id) AND m.expires_at <= now()
    RETURNING m.user_id, m.role, m.expires_at
)
SELECT g.user_id, g.role, g.expires_at, u.uuid AS user_uuid
FROM gone g JOIN users u ON u.id = g.user_id
ORDER BY g.user_id;

-- name: WorkLeavesProjectsUnmanaged :one
-- Whether the user is the only active permanent manager of an open project that
-- has other active members. Temporary managers do not count: their access ends.
SELECT EXISTS (
    SELECT 1 FROM work_project_members m
    JOIN work_projects p ON p.organization_id = m.organization_id AND p.id = m.project_id AND p.archived_at IS NULL
    WHERE m.organization_id = sqlc.arg(organization_id) AND m.user_id = sqlc.arg(user_id) AND m.role = 'manager'
      AND m.expires_at IS NULL
      AND (SELECT COUNT(*) > 0 AND COUNT(*) FILTER (WHERE o.role = 'manager' AND o.expires_at IS NULL) = 0
           FROM work_project_members o
           JOIN users u ON u.id = o.user_id AND u.status = 'active' AND u.deleted_at IS NULL AND u.deactivated_at IS NULL
           WHERE o.organization_id = m.organization_id AND o.project_id = m.project_id AND o.user_id <> m.user_id
             AND (o.expires_at IS NULL OR o.expires_at > now()))
)::boolean;

-- name: ListWorkProjectDepartments :many
SELECT d.uuid, d.name, d.color
FROM work_project_departments pd
JOIN departments d ON d.organization_id = pd.organization_id AND d.id = pd.department_id
WHERE pd.organization_id = sqlc.arg(organization_id) AND pd.project_id = sqlc.arg(project_id)
ORDER BY d.sort_order, lower(d.name), d.id;

-- name: ClearWorkProjectDepartments :exec
DELETE FROM work_project_departments
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id);

-- name: AddWorkProjectDepartments :execrows
INSERT INTO work_project_departments (organization_id, project_id, department_id)
SELECT d.organization_id, sqlc.arg(project_id), d.id FROM departments d
WHERE d.organization_id = sqlc.arg(organization_id) AND d.uuid = ANY(sqlc.arg(uuids)::uuid[]);

-- name: ListWorkProjectEnvironments :many
SELECT * FROM work_project_environments
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
ORDER BY array_position(ARRAY['prod', 'stage', 'dev'], kind), lower(name), id;

-- name: CreateWorkProjectEnvironment :one
INSERT INTO work_project_environments (organization_id, project_id, kind, name, url)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(kind), sqlc.arg(name), sqlc.arg(url))
RETURNING *;

-- name: UpdateWorkProjectEnvironment :one
UPDATE work_project_environments
SET kind = COALESCE(sqlc.narg(kind), kind), name = COALESCE(sqlc.narg(name), name), url = COALESCE(sqlc.narg(url), url)
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND uuid = sqlc.arg(uuid)
RETURNING *;

-- name: DeleteWorkProjectEnvironment :execrows
DELETE FROM work_project_environments
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND uuid = sqlc.arg(uuid);

-- name: GetWorkProjectView :one
-- Same columns as ListWorkProjects.
SELECT p.id, p.uuid, p.key, p.name, p.description, p.privacy, p.label_required, p.estimation_measure,
       COALESCE(p.estimation_measure, ds.estimation_measure, 'none')::text AS effective_estimation_measure, p.version, p.archived_at, p.created_at, p.updated_at, p.ai_enabled,
       d.uuid AS department_uuid, d.name AS department_name, d.color AS department_color
FROM work_projects p
JOIN departments d ON d.organization_id = p.organization_id AND d.id = p.owner_department_id
LEFT JOIN work_department_settings ds
       ON ds.organization_id = p.organization_id AND ds.department_id = p.owner_department_id
WHERE p.organization_id = sqlc.arg(organization_id) AND p.id = sqlc.arg(id);

-- name: SetWorkProjectSLAPolicy :exec
UPDATE work_projects SET sla_policy_id = sqlc.narg(sla_policy_id), version = version + 1
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);
