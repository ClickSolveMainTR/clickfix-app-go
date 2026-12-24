-- Status, label and priority sets of the work management module (TMS-21).

-- name: WorkConfigSets :many
-- The set of each kind that counts for a project (with its owner department),
-- a department or, without ids, the organization.
SELECT DISTINCT ON (kind) * FROM work_config_sets
WHERE organization_id = sqlc.arg(organization_id)
  AND (project_id = sqlc.narg(project_id) OR department_id = sqlc.narg(department_id)
       OR (project_id IS NULL AND department_id IS NULL))
ORDER BY kind, project_id IS NULL, department_id IS NULL;

-- name: WorkConfigItems :many
SELECT * FROM work_config_items
WHERE organization_id = sqlc.arg(organization_id) AND set_id = ANY(sqlc.arg(set_ids)::bigint[])
ORDER BY set_id, sort_order, id;

-- name: AddWorkConfigSet :exec
-- Version 0 is a set that has not been saved yet.
INSERT INTO work_config_sets (organization_id, kind, department_id, project_id, version)
VALUES (sqlc.arg(organization_id), sqlc.arg(kind), sqlc.narg(department_id), sqlc.narg(project_id), 0)
ON CONFLICT DO NOTHING;

-- name: LockWorkConfigSet :one
-- The set of exactly this scope. Serializes its changes until the transaction ends.
SELECT * FROM work_config_sets
WHERE organization_id = sqlc.arg(organization_id) AND kind = sqlc.arg(kind)
  AND department_id IS NOT DISTINCT FROM sqlc.narg(department_id)
  AND project_id IS NOT DISTINCT FROM sqlc.narg(project_id)
FOR UPDATE;

-- name: TouchWorkConfigSet :exec
UPDATE work_config_sets SET version = version + 1
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: DeleteWorkConfigSet :execrows
-- Never the set of the organization: everything inherits from it.
DELETE FROM work_config_sets
WHERE organization_id = sqlc.arg(organization_id) AND kind = sqlc.arg(kind)
  AND (department_id = sqlc.narg(department_id) OR project_id = sqlc.narg(project_id));

-- name: AddWorkConfigItem :exec
INSERT INTO work_config_items (organization_id, set_id, kind, name, color, category, is_default, sort_order)
VALUES (sqlc.arg(organization_id), sqlc.arg(set_id), sqlc.arg(kind), sqlc.arg(name), sqlc.arg(color),
        sqlc.narg(category), sqlc.arg(is_default), sqlc.arg(sort_order));

-- name: UpdateWorkConfigItem :exec
UPDATE work_config_items
SET name = sqlc.arg(name), color = sqlc.arg(color), category = sqlc.narg(category),
    is_default = sqlc.arg(is_default), sort_order = sqlc.arg(sort_order)
WHERE organization_id = sqlc.arg(organization_id) AND set_id = sqlc.arg(set_id) AND id = sqlc.arg(id);

-- name: DeleteWorkConfigItem :exec
DELETE FROM work_config_items
WHERE organization_id = sqlc.arg(organization_id) AND set_id = sqlc.arg(set_id) AND id = sqlc.arg(id);

-- name: ClearWorkConfigDefault :exec
-- Before the default moves to another item: only one may have it at a time.
UPDATE work_config_items SET is_default = false
WHERE organization_id = sqlc.arg(organization_id) AND set_id = sqlc.arg(set_id) AND is_default;
