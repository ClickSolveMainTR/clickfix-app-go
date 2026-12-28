-- Git repositories linked to a project (TMS-54). Every query is scoped by
-- organization_id except the webhook lookup, where the link uuid and its secret
-- are what identify the caller.

-- name: ListWorkGitRepositories :many
SELECT * FROM work_git_repositories
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
ORDER BY lower(repository), id;

-- name: CreateWorkGitRepository :one
INSERT INTO work_git_repositories (organization_id, project_id, provider, repository, webhook_secret_enc)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(provider), sqlc.arg(repository), sqlc.arg(webhook_secret_enc))
RETURNING *;

-- name: DeleteWorkGitRepository :one
DELETE FROM work_git_repositories
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND uuid = sqlc.arg(uuid)
RETURNING *;

-- name: GetWorkGitRepositoryForWebhook :one
SELECT * FROM work_git_repositories WHERE uuid = sqlc.arg(uuid);

-- name: TouchWorkGitDelivery :exec
UPDATE work_git_repositories SET last_delivery_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);
