-- Work management access (TMS-7). Every query is scoped by organization_id.

-- name: WorkAuthzVersion :one
-- 0 until the organization's access data changes for the first time.
SELECT COALESCE(MAX(version), 0)::bigint FROM work_authz_versions
WHERE organization_id = sqlc.arg(organization_id);

-- name: WorkTuplesBySubjects :many
-- Tuples whose subject is one of the given records: stored ones, and the team
-- and department structure in the same form.
SELECT w.object_type, w.object_id, w.relation, w.subject_type, w.subject_id, w.subject_relation
FROM work_relation_tuples w
WHERE w.organization_id = sqlc.arg(organization_id)
  AND w.subject_type = sqlc.arg(subject_type)::text AND w.subject_id = ANY(sqlc.arg(subject_ids)::bigint[])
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
  AND sqlc.arg(subject_type)::text = 'team' AND c.parent_id = ANY(sqlc.arg(subject_ids)::bigint[]);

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

-- name: WorkAddTuple :exec
INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id, subject_relation)
VALUES (sqlc.arg(organization_id), sqlc.arg(object_type), sqlc.arg(object_id), sqlc.arg(relation),
        sqlc.arg(subject_type), sqlc.arg(subject_id), sqlc.arg(subject_relation))
ON CONFLICT DO NOTHING;

-- name: WorkRemoveTuple :exec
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
