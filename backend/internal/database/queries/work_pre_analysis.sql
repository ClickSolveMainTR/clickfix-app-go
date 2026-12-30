-- The pre-analysis of requests (CF-293). Every query is scoped by
-- organization_id.

-- name: GetWorkPreAnalysisEnabled :one
SELECT enabled FROM work_pre_analysis_settings
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id);

-- name: SaveWorkPreAnalysisEnabled :exec
INSERT INTO work_pre_analysis_settings (organization_id, project_id, enabled, updated_by, updated_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(enabled), sqlc.arg(updated_by), now())
ON CONFLICT (organization_id, project_id) DO UPDATE
SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = now();

-- name: GetWorkPreAnalysis :one
SELECT a.*, m.uuid AS module_uuid, m.name AS module_name
FROM work_pre_analyses a
LEFT JOIN work_code_modules m ON m.organization_id = a.organization_id AND m.id = a.module_id
WHERE a.organization_id = sqlc.arg(organization_id) AND a.conversation_id = sqlc.arg(conversation_id);

-- name: LockWorkPreAnalysis :one
SELECT * FROM work_pre_analyses
WHERE organization_id = sqlc.arg(organization_id) AND conversation_id = sqlc.arg(conversation_id)
FOR UPDATE;

-- name: StartWorkPreAnalysis :one
-- Claims the pre-analysis of a request: a new one, or one being made again.
-- A ready, failed or rejected one is made again only when asked (again =
-- true); a pending one is taken over, as its run stopped half way.
INSERT INTO work_pre_analyses (organization_id, conversation_id, project_id, status)
VALUES (sqlc.arg(organization_id), sqlc.arg(conversation_id), sqlc.arg(project_id), 'pending')
ON CONFLICT (organization_id, conversation_id) DO UPDATE
SET status = 'pending', reason = '', project_id = EXCLUDED.project_id
WHERE sqlc.arg(again)::boolean OR work_pre_analyses.status = 'pending'
RETURNING *;

-- name: FinishWorkPreAnalysis :one
UPDATE work_pre_analyses
SET status = sqlc.arg(status), reason = sqlc.arg(reason), summary = sqlc.arg(summary), module_id = sqlc.narg(module_id),
    files = sqlc.arg(files)::text[], acceptance = sqlc.arg(acceptance)::text[], questions = sqlc.arg(questions)::text[],
    estimate_kind = sqlc.arg(estimate_kind), estimate_points = sqlc.narg(estimate_points), estimate_seconds = sqlc.narg(estimate_seconds),
    edited = false, edited_by = NULL, generated_at = CASE WHEN sqlc.arg(status) = 'ready' THEN now() ELSE generated_at END
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: EditWorkPreAnalysis :one
UPDATE work_pre_analyses
SET summary = sqlc.arg(summary), module_id = sqlc.narg(module_id), files = sqlc.arg(files)::text[],
    acceptance = sqlc.arg(acceptance)::text[], questions = sqlc.arg(questions)::text[], edited = true, edited_by = sqlc.arg(edited_by)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: RejectWorkPreAnalysis :one
UPDATE work_pre_analyses SET status = 'rejected', edited_by = sqlc.arg(edited_by)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id)
RETURNING *;
