-- Branches, commits and pull requests of a task (TMS-55). Every query is scoped
-- by organization_id.

-- name: ListWorkTasksByNumbers :many
SELECT id, uuid, number FROM work_tasks
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
  AND number = ANY(sqlc.arg(numbers)::bigint[]) AND deleted_at IS NULL;

-- name: GetWorkTaskGitLinkState :one
SELECT state FROM work_task_git_links
WHERE organization_id = sqlc.arg(organization_id) AND task_id = sqlc.arg(task_id) AND repository_id = sqlc.arg(repository_id)
  AND kind = sqlc.arg(kind) AND external_id = sqlc.arg(external_id);

-- name: UpsertWorkTaskGitLink :one
INSERT INTO work_task_git_links (organization_id, task_id, repository_id, kind, external_id, title, url, state, source_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(task_id), sqlc.arg(repository_id), sqlc.arg(kind), sqlc.arg(external_id),
        sqlc.arg(title), sqlc.arg(url), sqlc.arg(state), sqlc.arg(source_at))
ON CONFLICT (organization_id, task_id, repository_id, kind, external_id) DO UPDATE
SET title = EXCLUDED.title, url = EXCLUDED.url, state = EXCLUDED.state, source_at = EXCLUDED.source_at
WHERE work_task_git_links.source_at <= EXCLUDED.source_at
  AND (work_task_git_links.title, work_task_git_links.url, work_task_git_links.state)
      IS DISTINCT FROM (EXCLUDED.title, EXCLUDED.url, EXCLUDED.state)
RETURNING (xmax = 0)::boolean AS inserted;

-- name: DeleteOtherWorkTaskGitLinks :many
DELETE FROM work_task_git_links AS l
WHERE l.organization_id = sqlc.arg(organization_id) AND l.repository_id = sqlc.arg(repository_id)
  AND l.kind = sqlc.arg(kind) AND l.external_id = sqlc.arg(external_id)
  AND l.source_at <= sqlc.arg(source_at) AND NOT (l.task_id = ANY(sqlc.arg(keep_task_ids)::bigint[]))
RETURNING l.task_id;

-- name: GetWorkTaskUUID :one
SELECT uuid FROM work_tasks WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: ListWorkTaskGitLinks :many
SELECT l.kind, l.external_id, l.title, l.url, l.state, l.source_at, r.repository
FROM work_task_git_links l
JOIN work_git_repositories r ON r.organization_id = l.organization_id AND r.id = l.repository_id
WHERE l.organization_id = sqlc.arg(organization_id) AND l.task_id = sqlc.arg(task_id)
ORDER BY l.source_at DESC, l.external_id
LIMIT 200;
