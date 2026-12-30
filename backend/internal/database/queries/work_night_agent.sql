-- The night agent of work management (CF-295).

-- name: GetWorkNightAgentSettings :one
SELECT * FROM work_night_agent_settings
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id);

-- name: SaveWorkNightAgentSettings :one
INSERT INTO work_night_agent_settings (organization_id, project_id, enabled, provider, max_runs, max_minutes, max_cost_cents, updated_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(enabled), sqlc.arg(provider), sqlc.arg(max_runs),
        sqlc.arg(max_minutes), sqlc.arg(max_cost_cents), sqlc.narg(updated_by))
ON CONFLICT (organization_id, project_id) DO UPDATE
SET enabled = EXCLUDED.enabled, provider = EXCLUDED.provider, max_runs = EXCLUDED.max_runs,
    max_minutes = EXCLUDED.max_minutes, max_cost_cents = EXCLUDED.max_cost_cents,
    updated_by = EXCLUDED.updated_by, updated_at = now()
RETURNING *;

-- name: ListWorkNightAgentProjects :many
-- The projects that have the agent on, with their organization's working
-- day (the morning summary's hours, 9 to 18 when it has none).
SELECT s.*, o.timezone,
       COALESCE(m.start_hour, 9)::smallint AS start_hour,
       COALESCE(m.end_hour, 18)::smallint AS end_hour
FROM work_night_agent_settings s
JOIN organizations o ON o.id = s.organization_id
JOIN work_projects p ON p.organization_id = s.organization_id AND p.id = s.project_id AND p.archived_at IS NULL
LEFT JOIN work_morning_summary_settings m ON m.organization_id = s.organization_id
WHERE s.enabled
ORDER BY s.organization_id, s.project_id;

-- name: ListWorkNightAgentCandidates :many
-- Requests of a project that came in the window, whose pre-analysis is ready
-- and that have no run yet, oldest first.
SELECT c.id AS conversation_id, c.uuid, c.number, c.subject, c.created_at
FROM work_requests r
JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id AND c.deleted_at IS NULL AND c.merged_into_id IS NULL
JOIN work_pre_analyses a ON a.organization_id = r.organization_id AND a.conversation_id = r.conversation_id AND a.status = 'ready'
WHERE r.organization_id = sqlc.arg(organization_id) AND r.project_id = sqlc.arg(project_id)
  AND c.created_at >= sqlc.arg(window_start) AND c.created_at < sqlc.arg(window_end)
  AND NOT EXISTS (SELECT 1 FROM work_night_agent_runs x
                  WHERE x.organization_id = r.organization_id AND x.conversation_id = r.conversation_id)
ORDER BY c.created_at, c.id
LIMIT sqlc.arg(max_rows);

-- name: CountWorkNightAgentRuns :one
-- The runs a project started since a time: the night's share of its limit.
SELECT count(*)::int FROM work_night_agent_runs
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
  AND created_at >= sqlc.arg(since);

-- name: CreateWorkNightAgentRun :one
-- A second start of the same request finds the run there and gets no row.
INSERT INTO work_night_agent_runs (organization_id, project_id, conversation_id, status, reason, runner, provider, repository, deadline, finished_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(conversation_id), sqlc.arg(status), sqlc.arg(reason),
        sqlc.arg(runner), sqlc.arg(provider), sqlc.arg(repository), sqlc.arg(deadline),
        CASE WHEN sqlc.arg(status)::text = 'running' THEN NULL ELSE now() END)
ON CONFLICT (organization_id, conversation_id) DO NOTHING
RETURNING *;

-- name: StartedWorkNightAgentRun :exec
UPDATE work_night_agent_runs
SET external_id = sqlc.arg(external_id), callback_hash = sqlc.arg(callback_hash), branch = sqlc.arg(branch)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND status = 'running';

-- name: ListRunningWorkNightAgentRuns :many
SELECT * FROM work_night_agent_runs WHERE status = 'running' ORDER BY id LIMIT 100;

-- name: GetWorkNightAgentRunByUUID :one
SELECT * FROM work_night_agent_runs WHERE uuid = sqlc.arg(uuid);

-- name: FinishWorkNightAgentRun :one
-- Only a running run finishes: a repeated report changes nothing.
UPDATE work_night_agent_runs
SET status = sqlc.arg(status), reason = sqlc.arg(reason), pull_request_url = sqlc.arg(pull_request_url),
    preview_url = sqlc.arg(preview_url), summary = sqlc.arg(summary), tests = sqlc.arg(tests),
    cost_cents = sqlc.arg(cost_cents), finished_at = now(), callback_hash = ''
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND status = 'running'
RETURNING *;

-- name: ListWorkNightAgentRuns :many
SELECT x.*, c.uuid AS request_uuid, c.number AS request_number, c.subject AS request_subject
FROM work_night_agent_runs x
JOIN conversations c ON c.organization_id = x.organization_id AND c.id = x.conversation_id
WHERE x.organization_id = sqlc.arg(organization_id) AND x.project_id = sqlc.arg(project_id)
ORDER BY x.created_at DESC, x.id DESC
LIMIT 50;

-- name: GetWorkGitRepositoryByName :one
-- The repository a project links for webhooks (TMS-54), to link a pull request.
SELECT id FROM work_git_repositories
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
  AND provider = 'github' AND lower(repository) = lower(sqlc.arg(repository)::text)
LIMIT 1;
