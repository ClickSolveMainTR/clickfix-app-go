-- The morning summary of work management (CF-296).

-- name: GetWorkMorningSummarySettings :one
SELECT o.timezone,
       COALESCE(s.enabled, false)::boolean AS enabled,
       COALESCE(s.start_hour, 9)::smallint AS start_hour,
       COALESCE(s.end_hour, 18)::smallint AS end_hour
FROM organizations o
LEFT JOIN work_morning_summary_settings s ON s.organization_id = o.id
WHERE o.id = sqlc.arg(organization_id);

-- name: SaveWorkMorningSummarySettings :one
INSERT INTO work_morning_summary_settings (organization_id, enabled, start_hour, end_hour, updated_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(enabled), sqlc.arg(start_hour), sqlc.arg(end_hour), sqlc.narg(updated_by))
ON CONFLICT (organization_id) DO UPDATE
SET enabled = EXCLUDED.enabled, start_hour = EXCLUDED.start_hour, end_hour = EXCLUDED.end_hour, updated_by = EXCLUDED.updated_by
RETURNING enabled, start_hour, end_hour;

-- name: ListWorkMorningSummaryOrganizations :many
-- The organizations that have the summary on, for the job.
SELECT s.organization_id, o.timezone, s.start_hour, s.end_hour, s.last_sent_on
FROM work_morning_summary_settings s
JOIN organizations o ON o.id = s.organization_id
WHERE s.enabled
ORDER BY s.organization_id;

-- name: LockWorkMorningSummarySettings :one
SELECT enabled, start_hour, end_hour, last_sent_on
FROM work_morning_summary_settings
WHERE organization_id = sqlc.arg(organization_id)
FOR UPDATE;

-- name: MarkWorkMorningSummarySent :exec
UPDATE work_morning_summary_settings SET last_sent_on = sqlc.arg(day)
WHERE organization_id = sqlc.arg(organization_id);

-- name: CreateWorkMorningSummary :one
INSERT INTO work_morning_summaries (organization_id, day, window_start, window_end)
VALUES (sqlc.arg(organization_id), sqlc.arg(day), sqlc.arg(window_start), sqlc.arg(window_end))
ON CONFLICT (organization_id, day) DO NOTHING
RETURNING id, uuid;

-- name: GetWorkMorningSummary :one
-- A summary by its uuid, or with no uuid the latest one.
SELECT m.uuid, m.day, m.window_start, m.window_end, o.timezone
FROM work_morning_summaries m
JOIN organizations o ON o.id = m.organization_id
WHERE m.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(uuid)::uuid IS NULL OR m.uuid = sqlc.narg(uuid)::uuid)
ORDER BY m.day DESC
LIMIT 1;

-- name: ListWorkMorningRequests :many
-- The requests that came in a window to the given projects and that the
-- viewer also sees in the inbox (the rule of ListWorkRequests), with their
-- pre-analysis (CF-293) and night agent run (CF-295).
SELECT c.uuid, c.number, c.subject, c.created_at,
       p.uuid AS project_uuid, p.name AS project_name, p.privacy AS project_privacy,
       COALESCE(a.status, '')::text AS analysis_status, COALESCE(a.reason, '')::text AS analysis_reason,
       COALESCE(cardinality(a.questions), 0)::int AS analysis_questions,
       COALESCE(cardinality(a.acceptance), 0)::int AS analysis_acceptance,
       COALESCE(n.status, '')::text AS night_status, COALESCE(n.reason, '')::text AS night_reason,
       COALESCE(n.pull_request_url, '')::text AS night_pull_request_url
FROM work_requests r
JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id AND c.deleted_at IS NULL AND c.merged_into_id IS NULL
JOIN work_projects p ON p.organization_id = r.organization_id AND p.id = r.project_id AND p.archived_at IS NULL
LEFT JOIN work_pre_analyses a ON a.organization_id = r.organization_id AND a.conversation_id = r.conversation_id
LEFT JOIN work_night_agent_runs n ON n.organization_id = r.organization_id AND n.conversation_id = r.conversation_id
WHERE r.organization_id = sqlc.arg(organization_id)
  AND r.project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND c.created_at >= sqlc.arg(window_start) AND c.created_at < sqlc.arg(window_end)
  AND (sqlc.arg(see_all)::boolean
       OR c.assignee_user_id = sqlc.arg(viewer_id)::bigint
       OR c.assignee_team_id = ANY(sqlc.arg(viewer_team_ids)::bigint[])
       OR (c.assignee_user_id IS NULL AND c.assignee_team_id IS NULL)
       OR EXISTS (SELECT 1 FROM conversation_participants vp
                  WHERE vp.organization_id = c.organization_id AND vp.conversation_id = c.id
                    AND vp.user_id = sqlc.arg(viewer_id)::bigint))
ORDER BY c.created_at, c.id
LIMIT 200;

-- name: ListWorkMorningPullRequests :many
-- The pull requests of the tasks of the given requests.
SELECT DISTINCT c.uuid AS request_uuid, g.title, g.url, g.state
FROM work_request_tasks l
JOIN conversations c ON c.organization_id = l.organization_id AND c.id = l.conversation_id
JOIN work_tasks t ON t.organization_id = l.organization_id AND t.id = l.task_id AND t.deleted_at IS NULL
JOIN work_task_git_links g ON g.organization_id = t.organization_id AND g.task_id = t.id AND g.kind = 'pull_request'
WHERE l.organization_id = sqlc.arg(organization_id) AND c.uuid = ANY(sqlc.arg(request_uuids)::uuid[])
ORDER BY c.uuid, g.url;

-- name: ListWorkMembersWithAccess :many
-- The active members with tenant.work.access: who a summary may go to.
SELECT DISTINCT om.user_id
FROM organization_members om
JOIN organization_member_roles mr ON mr.organization_id = om.organization_id AND mr.member_id = om.id
JOIN role_permissions rp ON rp.role_id = mr.role_id
JOIN permissions pm ON pm.id = rp.permission_id AND pm.slug = 'tenant.work.access'
JOIN users u ON u.id = om.user_id AND u.status = 'active' AND u.deleted_at IS NULL
WHERE om.organization_id = sqlc.arg(organization_id)
ORDER BY om.user_id;
