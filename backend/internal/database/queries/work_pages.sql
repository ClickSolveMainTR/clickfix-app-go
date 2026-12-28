-- Notes and wiki pages of work management (TMS-38). The three ids of a space
-- are compared as a whole: exactly one of them is set.

-- name: ListWorkPageDepartments :many
-- Departments whose wiki the person reads: those they belong to, directly or
-- by a team, and those a role shows them (ids).
SELECT d.id, d.uuid, d.name,
       (EXISTS (SELECT 1 FROM department_members dm
                WHERE dm.organization_id = d.organization_id AND dm.department_id = d.id AND dm.user_id = sqlc.arg(user_id))
        OR EXISTS (SELECT 1 FROM team_members tm JOIN teams t ON t.organization_id = tm.organization_id AND t.id = tm.team_id
                WHERE tm.organization_id = d.organization_id AND t.department_id = d.id AND tm.user_id = sqlc.arg(user_id)))::boolean AS is_member
FROM departments d
WHERE d.organization_id = sqlc.arg(organization_id)
  AND (d.id = ANY(sqlc.arg(ids)::bigint[])
       OR EXISTS (SELECT 1 FROM department_members dm
                  WHERE dm.organization_id = d.organization_id AND dm.department_id = d.id AND dm.user_id = sqlc.arg(user_id))
       OR EXISTS (SELECT 1 FROM team_members tm JOIN teams t ON t.organization_id = tm.organization_id AND t.id = tm.team_id
                  WHERE tm.organization_id = d.organization_id AND t.department_id = d.id AND tm.user_id = sqlc.arg(user_id)))
ORDER BY d.sort_order, lower(d.name), d.id;

-- name: LockWorkPages :exec
-- Serializes changes of the pages of one organization.
SELECT pg_advisory_xact_lock(hashtextextended('work_pages', sqlc.arg(organization_id)::bigint));

-- name: ListWorkPages :many
-- The pages of one space without their text; with deleted, what is in its trash.
SELECT p.id, p.uuid, p.parent_id, p.title, p.updated_at, p.deleted_at, p.deleted_with
FROM work_pages p
WHERE p.organization_id = sqlc.arg(organization_id)
  AND p.owner_user_id IS NOT DISTINCT FROM sqlc.narg(owner_user_id)::bigint
  AND p.department_id IS NOT DISTINCT FROM sqlc.narg(department_id)::bigint
  AND p.project_id IS NOT DISTINCT FROM sqlc.narg(project_id)::bigint
  AND (p.deleted_at IS NOT NULL) = sqlc.arg(deleted)::boolean
ORDER BY lower(p.title), p.id;

-- name: GetWorkPage :one
SELECT * FROM work_pages WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: CreateWorkPage :one
INSERT INTO work_pages (organization_id, owner_user_id, department_id, project_id, parent_id, title, body, created_by)
VALUES (sqlc.arg(organization_id), sqlc.narg(owner_user_id), sqlc.narg(department_id), sqlc.narg(project_id),
        sqlc.narg(parent_id), sqlc.arg(title), sqlc.arg(body), sqlc.narg(created_by))
RETURNING *;

-- name: AddWorkPageVersion :exec
INSERT INTO work_page_versions (organization_id, page_id, version, title, body, restored_from, saved_by)
SELECT p.organization_id, p.id, p.version, p.title, p.body, sqlc.narg(restored_from), sqlc.narg(saved_by)
FROM work_pages p WHERE p.organization_id = sqlc.arg(organization_id) AND p.id = sqlc.arg(page_id);

-- name: SaveWorkPageText :exec
UPDATE work_pages SET title = sqlc.arg(title), body = sqlc.arg(body), version = version + 1, updated_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: MoveWorkPage :exec
UPDATE work_pages SET parent_id = sqlc.narg(parent_id)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: DeleteWorkPages :exec
-- Moves pages to the trash together.
UPDATE work_pages SET deleted_at = now(), deleted_with = sqlc.arg(deleted_with)::bigint
WHERE organization_id = sqlc.arg(organization_id) AND id = ANY(sqlc.arg(ids)::bigint[]) AND deleted_at IS NULL;

-- name: RestoreWorkPages :execrows
UPDATE work_pages SET deleted_at = NULL, deleted_with = NULL
WHERE organization_id = sqlc.arg(organization_id) AND deleted_with = sqlc.arg(deleted_with)::bigint;

-- name: DropWorkDepartmentPageTrash :exec
-- What is in the trash of a wiki does not keep its department.
DELETE FROM work_pages
WHERE organization_id = sqlc.arg(organization_id) AND department_id = sqlc.arg(department_id)::bigint AND deleted_at IS NOT NULL;

-- name: ListWorkPageVersions :many
SELECT v.version, v.title, v.restored_from, v.created_at, u.uuid AS saved_by_uuid, u.name AS saved_by_name, u.surname AS saved_by_surname
FROM work_page_versions v LEFT JOIN users u ON u.id = v.saved_by
WHERE v.organization_id = sqlc.arg(organization_id) AND v.page_id = sqlc.arg(page_id)
ORDER BY v.version DESC LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkPageVersions :one
SELECT count(*) FROM work_page_versions WHERE organization_id = sqlc.arg(organization_id) AND page_id = sqlc.arg(page_id);

-- name: GetWorkPageVersion :one
SELECT v.version, v.title, v.body, v.restored_from, v.created_at, u.uuid AS saved_by_uuid, u.name AS saved_by_name, u.surname AS saved_by_surname
FROM work_page_versions v LEFT JOIN users u ON u.id = v.saved_by
WHERE v.organization_id = sqlc.arg(organization_id) AND v.page_id = sqlc.arg(page_id) AND v.version = sqlc.arg(version);

-- name: GetWorkPageDraft :one
SELECT d.state FROM work_page_drafts d
WHERE d.organization_id = sqlc.arg(organization_id) AND d.page_id = sqlc.arg(page_id);

-- name: SaveWorkPageDraft :execrows
-- No row when the page was deleted meanwhile.
INSERT INTO work_page_drafts (organization_id, page_id, state)
SELECT p.organization_id, p.id, sqlc.arg(state)::bytea FROM work_pages p
WHERE p.organization_id = sqlc.arg(organization_id) AND p.id = sqlc.arg(page_id) AND p.deleted_at IS NULL
FOR SHARE
ON CONFLICT (organization_id, page_id) DO UPDATE SET state = EXCLUDED.state, updated_at = now();

-- name: DeleteWorkPageDrafts :exec
DELETE FROM work_page_drafts d
WHERE d.organization_id = sqlc.arg(organization_id) AND d.page_id = ANY(sqlc.arg(page_ids)::bigint[]);
