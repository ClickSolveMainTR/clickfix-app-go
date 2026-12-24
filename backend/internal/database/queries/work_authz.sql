-- Work management access (TMS-7). Every query is scoped by organization_id.

-- name: WorkAuthzVersion :one
-- 0 until the organization's access data changes for the first time.
SELECT COALESCE(MAX(version), 0)::bigint FROM work_authz_versions
WHERE organization_id = sqlc.arg(organization_id);

-- name: WorkTuplesBySubjects :many
-- Tuples whose subject is one of the given records: stored ones, and the team
-- and department structure in the same form. Tuples a private project pauses
-- are left out (TMS-10).
SELECT w.object_type, w.object_id, w.relation, w.subject_type, w.subject_id, w.subject_relation
FROM work_relation_tuples w
WHERE w.organization_id = sqlc.arg(organization_id)
  AND w.subject_type = sqlc.arg(subject_type)::text AND w.subject_id = ANY(sqlc.arg(subject_ids)::bigint[])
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
-- The tuples that count on one object: stored ones, and for a project what the
-- organization's owners and members get (see WorkTuplesBySubjects).
SELECT w.relation, w.subject_type, w.subject_id, w.subject_relation
FROM work_relation_tuples w
WHERE w.organization_id = sqlc.arg(organization_id)
  AND w.object_type = sqlc.arg(object_type)::text AND w.object_id = sqlc.arg(object_id)::bigint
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
-- asked). Roles a private project pauses count too: they come back.
WITH RECURSIVE up AS (
    SELECT t.id, t.parent_id, t.department_id FROM teams t
    WHERE t.organization_id = sqlc.arg(organization_id) AND t.id = sqlc.arg(team_id)::bigint
    UNION
    SELECT p.id, p.parent_id, p.department_id FROM teams p JOIN up ON p.id = up.parent_id
    WHERE p.organization_id = sqlc.arg(organization_id)
)
SELECT DISTINCT w.object_type, w.object_id FROM work_relation_tuples w
WHERE w.organization_id = sqlc.arg(organization_id) AND w.subject_relation = 'member'
  AND ((w.subject_type = 'team' AND w.subject_id IN (SELECT up.id FROM up))
    OR (w.subject_type = 'department' AND (w.subject_id = sqlc.arg(department_id)::bigint
        OR w.subject_id IN (SELECT up.department_id FROM up WHERE up.department_id IS NOT NULL))));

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
)::boolean;

-- name: WorkListRoles :many
-- Roles given directly on one organization, department or team. member_count
-- is how many people a team or department subject stands for.
SELECT w.relation, w.subject_type, w.created_at,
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
WHERE w.organization_id = sqlc.arg(organization_id)
  AND w.object_type = sqlc.arg(object_type) AND w.object_id = sqlc.arg(object_id)
ORDER BY w.id
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: WorkCountRoles :one
SELECT COUNT(*)::bigint FROM work_relation_tuples w
WHERE w.organization_id = sqlc.arg(organization_id)
  AND w.object_type = sqlc.arg(object_type) AND w.object_id = sqlc.arg(object_id);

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
INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id, subject_relation)
VALUES (sqlc.arg(organization_id), sqlc.arg(object_type), sqlc.arg(object_id), sqlc.arg(relation),
        sqlc.arg(subject_type), sqlc.arg(subject_id), sqlc.arg(subject_relation))
ON CONFLICT DO NOTHING;

-- name: WorkRemoveTuple :execrows
DELETE FROM work_relation_tuples
WHERE organization_id = sqlc.arg(organization_id)
  AND object_type = sqlc.arg(object_type) AND object_id = sqlc.arg(object_id) AND relation = sqlc.arg(relation)
  AND subject_type = sqlc.arg(subject_type) AND subject_id = sqlc.arg(subject_id) AND subject_relation = sqlc.arg(subject_relation);

-- name: WorkDeleteObjectTuples :exec
-- Every tuple that names the record, as object or as subject.
DELETE FROM work_relation_tuples
WHERE organization_id = sqlc.arg(organization_id)
  AND ((object_type = sqlc.arg(type)::text AND object_id = sqlc.arg(id)::bigint)
    OR (subject_type = sqlc.arg(type)::text AND subject_id = sqlc.arg(id)::bigint));
