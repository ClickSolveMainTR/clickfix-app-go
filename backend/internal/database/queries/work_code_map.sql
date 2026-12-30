-- The code map of work management projects (CF-292). Every query is scoped by
-- organization_id.

-- name: GetWorkCodeSettings :one
SELECT enabled FROM work_code_settings WHERE organization_id = sqlc.arg(organization_id);

-- name: SaveWorkCodeSettings :one
INSERT INTO work_code_settings (organization_id, enabled, updated_by, updated_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(enabled), sqlc.arg(updated_by), now())
ON CONFLICT (organization_id) DO UPDATE
SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = now()
RETURNING enabled;

-- name: GetWorkCodeRepository :one
SELECT * FROM work_code_repositories
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id);

-- name: SaveWorkCodeRepository :one
-- Linking another repository forgets the extraction of the old one.
INSERT INTO work_code_repositories (organization_id, project_id, provider, repository, branch, created_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(provider), sqlc.arg(repository), sqlc.arg(branch), sqlc.arg(created_by))
ON CONFLICT (organization_id, project_id) DO UPDATE
SET provider = EXCLUDED.provider, repository = EXCLUDED.repository, branch = EXCLUDED.branch,
    extracted_at = CASE WHEN lower(work_code_repositories.repository) = lower(EXCLUDED.repository)
                         AND work_code_repositories.branch = EXCLUDED.branch
                        THEN work_code_repositories.extracted_at END,
    extracted_commit = CASE WHEN lower(work_code_repositories.repository) = lower(EXCLUDED.repository)
                             AND work_code_repositories.branch = EXCLUDED.branch
                            THEN work_code_repositories.extracted_commit ELSE '' END
RETURNING *;

-- name: DeleteWorkCodeRepository :execrows
DELETE FROM work_code_repositories
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id);

-- name: MarkWorkCodeExtracted :exec
UPDATE work_code_repositories SET extracted_at = now(), extracted_commit = sqlc.arg(extracted_commit)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: ListWorkCodeModules :many
SELECT * FROM work_code_modules
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
ORDER BY lower(name), id;

-- name: GetWorkCodeModule :one
SELECT * FROM work_code_modules
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: CreateWorkCodeModule :one
INSERT INTO work_code_modules (organization_id, project_id, name, description, paths, owners, source, extract_key, edited)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(name), sqlc.arg(description), sqlc.arg(paths)::text[],
        sqlc.arg(owners)::text[], sqlc.arg(source), sqlc.narg(extract_key), sqlc.arg(edited))
RETURNING *;

-- name: UpdateWorkCodeModule :one
UPDATE work_code_modules
SET name = sqlc.arg(name), description = sqlc.arg(description), paths = sqlc.arg(paths)::text[],
    owners = sqlc.arg(owners)::text[], edited = sqlc.arg(edited)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: DeleteWorkCodeModule :execrows
DELETE FROM work_code_modules WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: GetWorkTaskCodeModule :one
-- The module of a task, only while it is of the task's project.
SELECT m.* FROM work_task_code_modules tm
JOIN work_tasks t ON t.organization_id = tm.organization_id AND t.id = tm.task_id
JOIN work_code_modules m ON m.organization_id = tm.organization_id AND m.id = tm.module_id
WHERE tm.organization_id = sqlc.arg(organization_id) AND tm.task_id = sqlc.arg(task_id) AND m.project_id = t.project_id;

-- name: SetWorkTaskCodeModule :exec
INSERT INTO work_task_code_modules (organization_id, task_id, module_id, set_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(task_id), sqlc.arg(module_id), sqlc.arg(set_by))
ON CONFLICT (organization_id, task_id) DO UPDATE
SET module_id = EXCLUDED.module_id, set_by = EXCLUDED.set_by, set_at = now();

-- name: ClearWorkTaskCodeModule :exec
DELETE FROM work_task_code_modules WHERE organization_id = sqlc.arg(organization_id) AND task_id = sqlc.arg(task_id);

-- name: GetWorkRequestCodeModule :one
-- The module of a request, only while it is of the request's project.
SELECT m.* FROM work_request_code_modules rm
JOIN work_requests r ON r.conversation_id = rm.conversation_id AND r.organization_id = rm.organization_id
JOIN work_code_modules m ON m.organization_id = rm.organization_id AND m.id = rm.module_id
WHERE rm.organization_id = sqlc.arg(organization_id) AND rm.conversation_id = sqlc.arg(conversation_id)
  AND m.project_id = r.project_id;

-- name: SetWorkRequestCodeModule :exec
INSERT INTO work_request_code_modules (organization_id, conversation_id, module_id, set_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(conversation_id), sqlc.arg(module_id), sqlc.arg(set_by))
ON CONFLICT (organization_id, conversation_id) DO UPDATE
SET module_id = EXCLUDED.module_id, set_by = EXCLUDED.set_by, set_at = now();

-- name: ClearWorkRequestCodeModule :exec
DELETE FROM work_request_code_modules
WHERE organization_id = sqlc.arg(organization_id) AND conversation_id = sqlc.arg(conversation_id);
