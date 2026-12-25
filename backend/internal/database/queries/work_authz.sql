-- Work management access (TMS-7). Every query is scoped by organization_id.

-- name: WorkAuthzVersion :one
-- version is 0 until the organization's access data changes for the first time.
-- boundary is the last start or end of temporary access that has passed (in
-- microseconds, 0 = none): time changes the access data too (TMS-12).
SELECT COALESCE((SELECT v.version FROM work_authz_versions v
                 WHERE v.organization_id = sqlc.arg(organization_id)), 0)::bigint AS version,
       COALESCE(EXTRACT(EPOCH FROM GREATEST(
           (SELECT GREATEST(
                     MAX(w.starts_at) FILTER (WHERE w.starts_at <= now()),
                     MAX(w.expires_at) FILTER (WHERE w.expires_at <= now()))
                 FROM work_relation_tuples w
                 WHERE w.organization_id = sqlc.arg(organization_id) AND w.expires_at IS NOT NULL),
           (SELECT MAX(b.expires_at) FROM work_break_glass b
                 WHERE b.organization_id = sqlc.arg(organization_id) AND b.revoked_at IS NULL AND b.expires_at <= now())
       )) * 1000000, 0)::bigint AS boundary;

-- name: WorkNow :one
-- Access windows are set and checked with the database clock.
SELECT now()::timestamptz;

-- name: WorkTuplesBySubjects :many
-- Tuples whose subject is one of the given records: stored ones, and the team
-- and department structure in the same form. Tuples a private project pauses
-- are left out (TMS-10), and so is temporary access outside its window. With
-- until, only access that lasts at least until then counts; 'infinity' leaves
-- the permanent ones (TMS-12). A custom role is one row per permission, with the
-- name of the permission as relation (TMS-9).
SELECT w.object_type, w.object_id, COALESCE(p.permission, w.relation)::text AS relation, w.subject_type, w.subject_id, w.subject_relation
FROM work_relation_tuples w
LEFT JOIN work_roles r ON r.organization_id = w.organization_id AND r.id = w.role_id
LEFT JOIN LATERAL unnest(r.permissions) AS p(permission) ON true
WHERE w.organization_id = sqlc.arg(organization_id)
  AND w.subject_type = sqlc.arg(subject_type)::text AND w.subject_id = ANY(sqlc.arg(subject_ids)::bigint[])
  AND (w.expires_at IS NULL OR (w.starts_at <= now() AND w.expires_at > now()
       AND w.expires_at >= COALESCE(sqlc.narg(until)::timestamptz, now())))
  AND NOT work_tuple_paused(w.organization_id, w.object_type, w.object_id, w.subject_type)
UNION ALL
SELECT 'team', tm.team_id, tm.role, 'user', tm.user_id, ''
FROM team_members tm
WHERE tm.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(subject_type)::text = 'user' AND tm.user_id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
SELECT 'department', dm.department_id, 'member', 'user', dm.user_id, ''
FROM department_members dm
WHERE dm.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(subject_type)::text = 'user' AND dm.user_id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
SELECT 'department', t.department_id::bigint, 'member', 'team', t.id, 'member'
FROM teams t
WHERE t.organization_id = sqlc.arg(organization_id) AND t.department_id IS NOT NULL
  AND sqlc.arg(subject_type)::text = 'team' AND t.id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
SELECT 'team', c.id, 'parent', 'team', c.parent_id::bigint, ''
FROM teams c
WHERE c.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(subject_type)::text = 'team' AND c.parent_id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
SELECT 'team', t.id, 'parent', 'department', t.department_id::bigint, ''
FROM teams t
WHERE t.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(subject_type)::text = 'department' AND t.department_id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
SELECT 'department', d.id, 'parent', 'organization', d.organization_id, ''
FROM departments d
WHERE d.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(subject_type)::text = 'organization' AND d.organization_id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
-- Sub-teams are in their parent's department, so these are whole branches
-- without a department.
SELECT 'team', t.id, 'parent', 'organization', t.organization_id, ''
FROM teams t
WHERE t.organization_id = sqlc.arg(organization_id) AND t.department_id IS NULL
  AND sqlc.arg(subject_type)::text = 'organization' AND t.organization_id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
SELECT 'organization', om.organization_id, 'member', 'user', om.user_id, ''
FROM organization_members om
WHERE om.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(subject_type)::text = 'user' AND om.user_id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
SELECT 'organization', om.organization_id, 'owner', 'user', om.user_id, ''
FROM organization_members om
JOIN organization_member_roles mr ON mr.organization_id = om.organization_id AND mr.member_id = om.id
JOIN roles r ON r.id = mr.role_id AND r.slug = 'owner' AND r.scope = 'tenant' AND r.organization_id IS NULL
WHERE om.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(subject_type)::text = 'user' AND om.user_id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
-- Break-glass access (TMS-13) is a temporary manager of the organization; the
-- check of until is the one above.
SELECT 'organization', b.organization_id, 'manager', 'user', b.user_id, ''
FROM work_break_glass b
WHERE b.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(subject_type)::text = 'user' AND b.user_id = ANY(sqlc.arg(subject_ids)::bigint[])
  AND b.revoked_at IS NULL AND b.expires_at > now()
  AND b.expires_at >= COALESCE(sqlc.narg(until)::timestamptz, now())
UNION ALL
-- Tasks dispatched to the department (TMS-61); a private project pauses them.
SELECT 'task', x.task_id, 'viewer', 'department', x.department_id, 'member'
FROM work_task_dispatches x
JOIN work_tasks t ON t.organization_id = x.organization_id AND t.id = x.task_id
WHERE x.organization_id = sqlc.arg(organization_id) AND x.ended_at IS NULL
  AND sqlc.arg(subject_type)::text = 'department' AND x.department_id = ANY(sqlc.arg(subject_ids)::bigint[])
  AND NOT EXISTS (SELECT 1 FROM work_private_projects pp WHERE pp.organization_id = t.organization_id AND pp.project_id = t.project_id)
UNION ALL
-- Owners manage every project, private ones too.
SELECT 'project', p.id, 'manager', 'organization', p.organization_id, 'owner'
FROM work_projects p
WHERE p.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(subject_type)::text = 'organization' AND p.organization_id = ANY(sqlc.arg(subject_ids)::bigint[])
UNION ALL
-- Every member sees internal projects.
SELECT 'project', p.id, 'viewer', 'organization', p.organization_id, 'member'
FROM work_projects p
WHERE p.organization_id = sqlc.arg(organization_id) AND p.privacy = 'internal'
  AND sqlc.arg(subject_type)::text = 'organization' AND p.organization_id = ANY(sqlc.arg(subject_ids)::bigint[]);

-- name: WorkTuplesByObject :many
-- The tuples that count on one object, now or once they start: stored ones, and for a project what the
-- organization's owners and members get (see WorkTuplesBySubjects).
SELECT w.relation, w.subject_type, w.subject_id, w.subject_relation
FROM work_relation_tuples w
WHERE w.organization_id = sqlc.arg(organization_id)
  AND w.object_type = sqlc.arg(object_type)::text AND w.object_id = sqlc.arg(object_id)::bigint
  AND (w.expires_at IS NULL OR w.expires_at > now())
  AND NOT work_tuple_paused(w.organization_id, w.object_type, w.object_id, w.subject_type)
UNION ALL
SELECT 'manager', 'organization', p.organization_id, 'owner'
FROM work_projects p
WHERE p.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(object_type)::text = 'project' AND p.id = sqlc.arg(object_id)::bigint
UNION ALL
SELECT 'viewer', 'organization', p.organization_id, 'member'
FROM work_projects p
WHERE p.organization_id = sqlc.arg(organization_id) AND p.privacy = 'internal'
  AND sqlc.arg(object_type)::text = 'project' AND p.id = sqlc.arg(object_id)::bigint;

-- name: WorkMemberRoleObjects :many
-- The objects on which a role is given to the members of the team, a team
-- above it or its department, or to the members of the department (0 = not
-- asked). Roles a private project pauses count too: they come back. So do
-- temporary roles that have not started yet. A task dispatched to the
-- department (TMS-61) counts as its project.
WITH RECURSIVE up AS (
    SELECT t.id, t.parent_id, t.department_id FROM teams t
    WHERE t.organization_id = sqlc.arg(organization_id) AND t.id = sqlc.arg(team_id)::bigint
    UNION
    SELECT p.id, p.parent_id, p.department_id FROM teams p JOIN up ON p.id = up.parent_id
    WHERE p.organization_id = sqlc.arg(organization_id)
)
SELECT DISTINCT w.object_type, w.object_id FROM work_relation_tuples w
WHERE w.organization_id = sqlc.arg(organization_id) AND w.subject_relation = 'member'
  AND (w.expires_at IS NULL OR w.expires_at > now())
  AND ((w.subject_type = 'team' AND w.subject_id IN (SELECT up.id FROM up))
    OR (w.subject_type = 'department' AND (w.subject_id = sqlc.arg(department_id)::bigint
        OR w.subject_id IN (SELECT up.department_id FROM up WHERE up.department_id IS NOT NULL))))
UNION
SELECT 'project', t.project_id FROM work_task_dispatches x
JOIN work_tasks t ON t.organization_id = x.organization_id AND t.id = x.task_id
WHERE x.organization_id = sqlc.arg(organization_id) AND x.ended_at IS NULL
  AND (x.department_id = sqlc.arg(department_id)::bigint
    OR x.department_id IN (SELECT up.department_id FROM up WHERE up.department_id IS NOT NULL));

-- name: WorkBranchCarriesAccess :one
-- Whether a role is given to the members of the team or of a team below it.
WITH RECURSIVE down AS (
    SELECT t.id FROM teams t
    WHERE t.organization_id = sqlc.arg(organization_id) AND t.id = sqlc.arg(team_id)::bigint
    UNION
    SELECT c.id FROM teams c JOIN down ON c.parent_id = down.id
    WHERE c.organization_id = sqlc.arg(organization_id)
)
SELECT EXISTS (
    SELECT 1 FROM work_relation_tuples w
    WHERE w.organization_id = sqlc.arg(organization_id) AND w.subject_type = 'team'
      AND w.subject_relation = 'member' AND w.subject_id IN (SELECT down.id FROM down)
      AND (w.expires_at IS NULL OR w.expires_at > now())
)::boolean;

-- name: WorkListRoles :many
-- Roles given directly on one organization, department or team. member_count
-- is how many people a team or department subject stands for.
SELECT w.relation, r.uuid AS role_uuid, r.name AS role_name, w.subject_type, w.created_at, w.starts_at, w.expires_at,
       COALESCE(u.uuid, t.uuid, d.uuid)::uuid AS subject_uuid,
       COALESCE(TRIM(u.name || ' ' || u.surname), t.name, d.name, '')::text AS subject_name,
       (CASE w.subject_type
            WHEN 'team' THEN (SELECT COUNT(*) FROM team_members tm
                WHERE tm.organization_id = w.organization_id AND tm.team_id = w.subject_id)
            WHEN 'department' THEN (SELECT COUNT(*) FROM (
                SELECT dm.user_id FROM department_members dm
                WHERE dm.organization_id = w.organization_id AND dm.department_id = w.subject_id
                UNION
                SELECT tm.user_id FROM team_members tm
                JOIN teams dt ON dt.organization_id = tm.organization_id AND dt.id = tm.team_id
                WHERE tm.organization_id = w.organization_id AND dt.department_id = w.subject_id) people)
            ELSE 1 END)::bigint AS member_count
FROM work_relation_tuples w
LEFT JOIN users u ON w.subject_type = 'user' AND u.id = w.subject_id
LEFT JOIN teams t ON w.subject_type = 'team' AND t.organization_id = w.organization_id AND t.id = w.subject_id
LEFT JOIN departments d ON w.subject_type = 'department' AND d.organization_id = w.organization_id AND d.id = w.subject_id
LEFT JOIN work_roles r ON r.organization_id = w.organization_id AND r.id = w.role_id
WHERE w.organization_id = sqlc.arg(organization_id)
  AND w.object_type = sqlc.arg(object_type) AND w.object_id = sqlc.arg(object_id)
  AND (w.expires_at IS NULL OR w.expires_at > now())
ORDER BY w.id
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: WorkAccessGrants :many
-- What is given now to one person, or to the members of their teams and
-- departments, with the names a screen shows (TMS-14). Which rows count is the
-- rule of WorkTuplesBySubjects. Roles on teams reach no project and are left
-- out. Open break-glass access has the relation break_glass.
SELECT w.object_type, w.object_id, w.relation, w.subject_type, w.subject_id, w.expires_at,
       r.uuid AS role_uuid, COALESCE(r.name, '')::text AS role_name,
       COALESCE(p.uuid, od.uuid, o.uuid)::uuid AS object_uuid, COALESCE(p.name, od.name, o.name, '')::text AS object_name,
       COALESCE(u.uuid, st.uuid, sd.uuid)::uuid AS subject_uuid,
       COALESCE(TRIM(u.name || ' ' || u.surname), st.name, sd.name, '')::text AS subject_name
FROM work_relation_tuples w
LEFT JOIN work_roles r ON r.organization_id = w.organization_id AND r.id = w.role_id
LEFT JOIN work_projects p ON w.object_type = 'project' AND p.organization_id = w.organization_id AND p.id = w.object_id
LEFT JOIN departments od ON w.object_type = 'department' AND od.organization_id = w.organization_id AND od.id = w.object_id
LEFT JOIN organizations o ON w.object_type = 'organization' AND o.id = w.object_id
LEFT JOIN users u ON w.subject_type = 'user' AND u.id = w.subject_id
LEFT JOIN teams st ON w.subject_type = 'team' AND st.organization_id = w.organization_id AND st.id = w.subject_id
LEFT JOIN departments sd ON w.subject_type = 'department' AND sd.organization_id = w.organization_id AND sd.id = w.subject_id
WHERE w.organization_id = sqlc.arg(organization_id) AND w.object_type <> 'team' AND w.relation <> 'parent'
  AND ((w.subject_type = 'user' AND w.subject_id = sqlc.arg(user_id)::bigint)
    OR (w.subject_type = 'team' AND w.subject_id = ANY(sqlc.arg(team_ids)::bigint[]))
    OR (w.subject_type = 'department' AND w.subject_id = ANY(sqlc.arg(department_ids)::bigint[])))
  AND (w.expires_at IS NULL OR (w.starts_at <= now() AND w.expires_at > now()))
  AND NOT work_tuple_paused(w.organization_id, w.object_type, w.object_id, w.subject_type)
UNION ALL
SELECT 'organization', b.organization_id, 'break_glass', 'user', b.user_id, b.expires_at, NULL::uuid, '', o.uuid, o.name, u.uuid,
       TRIM(u.name || ' ' || u.surname)
FROM work_break_glass b
JOIN organizations o ON o.id = b.organization_id
JOIN users u ON u.id = b.user_id
WHERE b.organization_id = sqlc.arg(organization_id) AND b.user_id = sqlc.arg(user_id)::bigint
  AND b.revoked_at IS NULL AND b.expires_at > now();

-- name: WorkAccessMember :one
-- A member and whether they may open the work module at all: without
-- tenant.work.access their work roles give nothing.
SELECT om.user_id, EXISTS (
    SELECT 1 FROM organization_member_roles mr
    JOIN roles r ON r.id = mr.role_id AND r.scope = 'tenant'
    JOIN role_permissions rp ON rp.role_id = mr.role_id
    JOIN permissions p ON p.id = rp.permission_id
    WHERE mr.organization_id = om.organization_id AND mr.member_id = om.id AND p.slug = 'tenant.work.access'
)::boolean AS has_module_access
FROM organization_members om
JOIN users u ON u.id = om.user_id AND u.deleted_at IS NULL
WHERE om.organization_id = sqlc.arg(organization_id) AND u.uuid = sqlc.arg(user_uuid);

-- name: WorkPrivateProjectIDs :many
SELECT project_id FROM work_private_projects
WHERE organization_id = sqlc.arg(organization_id) AND project_id = ANY(sqlc.arg(ids)::bigint[]);

-- name: WorkCountRoles :one
SELECT COUNT(*)::bigint FROM work_relation_tuples w
WHERE w.organization_id = sqlc.arg(organization_id)
  AND w.object_type = sqlc.arg(object_type) AND w.object_id = sqlc.arg(object_id)
  AND (w.expires_at IS NULL OR w.expires_at > now());

-- name: WorkLockMembers :many
-- FOR KEY SHARE on these three: a member, team or department that is being
-- deleted waits for the tuple, and its trigger then removes it.
SELECT user_id FROM organization_members
WHERE organization_id = sqlc.arg(organization_id) AND user_id = ANY(sqlc.arg(ids)::bigint[])
ORDER BY user_id FOR KEY SHARE;

-- name: WorkLockTeams :many
SELECT id FROM teams
WHERE organization_id = sqlc.arg(organization_id) AND id = ANY(sqlc.arg(ids)::bigint[])
ORDER BY id FOR KEY SHARE;

-- name: WorkLockDepartments :many
SELECT id FROM departments
WHERE organization_id = sqlc.arg(organization_id) AND id = ANY(sqlc.arg(ids)::bigint[])
ORDER BY id FOR KEY SHARE;

-- name: WorkAddTuple :execrows
-- A temporary tuple gets the new window, or becomes permanent without one. A
-- permanent tuple stays as it is (0 rows).
INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id, subject_relation, role_id, starts_at, expires_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(object_type), sqlc.arg(object_id), sqlc.arg(relation),
        sqlc.arg(subject_type), sqlc.arg(subject_id), sqlc.arg(subject_relation), sqlc.narg(role_id),
        sqlc.narg(starts_at), sqlc.narg(expires_at))
ON CONFLICT ON CONSTRAINT uq_work_relation_tuples DO UPDATE
    SET starts_at = EXCLUDED.starts_at, expires_at = EXCLUDED.expires_at, created_at = now()
    WHERE work_relation_tuples.expires_at IS NOT NULL;

-- name: WorkRemoveTuple :execrows
DELETE FROM work_relation_tuples
WHERE organization_id = sqlc.arg(organization_id)
  AND object_type = sqlc.arg(object_type) AND object_id = sqlc.arg(object_id) AND relation = sqlc.arg(relation)
  AND subject_type = sqlc.arg(subject_type) AND subject_id = sqlc.arg(subject_id) AND subject_relation = sqlc.arg(subject_relation)
  AND role_id IS NOT DISTINCT FROM sqlc.narg(role_id)::bigint;

-- name: WorkExpireRoles :many
-- Platform-wide worker: removes expired roles on organizations, departments and
-- teams. Project memberships end with WorkExpireProjectMembers. role is the name
-- of a system role or the uuid of a custom one.
WITH due AS (
    SELECT id FROM work_relation_tuples
    WHERE expires_at <= now() AND object_type <> 'project'
    ORDER BY id LIMIT sqlc.arg(limit_count) FOR UPDATE SKIP LOCKED
), gone AS (
    DELETE FROM work_relation_tuples w USING due WHERE w.id = due.id
    RETURNING w.id, w.organization_id, w.object_type, w.object_id, w.relation, w.role_id, w.subject_type, w.subject_id, w.expires_at
)
SELECT g.organization_id, g.object_type, g.object_id, COALESCE(r.uuid::text, g.relation)::text AS role, g.subject_type, g.expires_at,
       COALESCE(o.uuid, od.uuid, ot.uuid)::uuid AS object_uuid,
       COALESCE(su.uuid, sd.uuid, st.uuid)::uuid AS subject_uuid
FROM gone g
LEFT JOIN work_roles r ON r.organization_id = g.organization_id AND r.id = g.role_id
LEFT JOIN organizations o ON g.object_type = 'organization' AND o.id = g.object_id
LEFT JOIN departments od ON g.object_type = 'department' AND od.organization_id = g.organization_id AND od.id = g.object_id
LEFT JOIN teams ot ON g.object_type = 'team' AND ot.organization_id = g.organization_id AND ot.id = g.object_id
LEFT JOIN users su ON g.subject_type = 'user' AND su.id = g.subject_id
LEFT JOIN departments sd ON g.subject_type = 'department' AND sd.organization_id = g.organization_id AND sd.id = g.subject_id
LEFT JOIN teams st ON g.subject_type = 'team' AND st.organization_id = g.organization_id AND st.id = g.subject_id
ORDER BY g.id;

-- name: WorkDeleteObjectTuples :exec
-- Every tuple that names the record, as object or as subject.
DELETE FROM work_relation_tuples
WHERE organization_id = sqlc.arg(organization_id)
  AND ((object_type = sqlc.arg(type)::text AND object_id = sqlc.arg(id)::bigint)
    OR (subject_type = sqlc.arg(type)::text AND subject_id = sqlc.arg(id)::bigint));
