-- The waiting box of a project (TMS-50): mail that is no request yet.

-- name: IsWorkProjectCustomer :one
-- Whether the project invited the address, accepted or not. Not somebody whose
-- portal account is closed or whose contact is blocked.
SELECT EXISTS (
    SELECT 1 FROM work_project_customers pc
    LEFT JOIN work_portal_accounts a ON a.organization_id = pc.organization_id AND a.id = pc.account_id
    LEFT JOIN contacts c ON c.organization_id = a.organization_id AND c.id = a.contact_id
    WHERE pc.organization_id = sqlc.arg(organization_id) AND pc.project_id = sqlc.arg(project_id)
      AND (pc.email = sqlc.arg(email)::text OR a.email = sqlc.arg(email)::text)
      AND (a.id IS NULL OR (a.status = 'active' AND NOT c.blocked)));

-- name: AddWorkWaitingRequest :exec
INSERT INTO work_waiting_requests (organization_id, conversation_id, project_id, reason)
VALUES (sqlc.arg(organization_id), sqlc.arg(conversation_id), sqlc.arg(project_id), sqlc.arg(reason));

-- name: GetWorkWaitingRequest :one
SELECT w.project_id, w.reason, p.uuid AS project_uuid, p.key AS project_key, p.name AS project_name,
       (p.archived_at IS NOT NULL)::boolean AS archived
FROM work_waiting_requests w
JOIN work_projects p ON p.organization_id = w.organization_id AND p.id = w.project_id
WHERE w.organization_id = sqlc.arg(organization_id) AND w.conversation_id = sqlc.arg(conversation_id);

-- name: DeleteWorkWaitingRequest :execrows
DELETE FROM work_waiting_requests
WHERE organization_id = sqlc.arg(organization_id) AND conversation_id = sqlc.arg(conversation_id);

-- name: CopyWorkWaitingRequest :exec
-- A merge (then DeleteWorkWaitingRequest) or a split: the other conversation
-- waits as well unless it is a request already.
INSERT INTO work_waiting_requests (organization_id, conversation_id, project_id, reason, created_at)
SELECT w.organization_id, sqlc.arg(into_id)::bigint, w.project_id, w.reason, w.created_at
FROM work_waiting_requests w
WHERE w.organization_id = sqlc.arg(organization_id) AND w.conversation_id = sqlc.arg(from_id)
  AND NOT EXISTS (SELECT 1 FROM work_requests r WHERE r.organization_id = w.organization_id AND r.conversation_id = sqlc.arg(into_id)::bigint)
ON CONFLICT (conversation_id) DO NOTHING;

-- name: DropAnsweredWorkWaitingRequest :exec
-- After a merge brought a project along: a request does not wait.
DELETE FROM work_waiting_requests w
WHERE w.organization_id = sqlc.arg(organization_id) AND w.conversation_id = sqlc.arg(conversation_id)
  AND EXISTS (SELECT 1 FROM work_requests r WHERE r.organization_id = w.organization_id AND r.conversation_id = w.conversation_id);

-- name: ListWorkWaitingRequests :many
-- What waits in a project and the viewer also sees in the inbox: the rule of
-- ListWorkRequests. The latest comes first.
SELECT c.uuid, c.number, c.subject, c.last_message_preview, w.reason, w.created_at,
       ct.uuid AS contact_uuid, ct.name AS contact_name, COALESCE(ct.email, '')::text AS contact_email,
       count(*) OVER () AS total
FROM work_waiting_requests w
JOIN conversations c ON c.organization_id = w.organization_id AND c.id = w.conversation_id AND c.deleted_at IS NULL AND c.merged_into_id IS NULL
JOIN contacts ct ON ct.organization_id = c.organization_id AND ct.id = c.contact_id
WHERE w.organization_id = sqlc.arg(organization_id) AND w.project_id = sqlc.arg(project_id)
  AND (sqlc.arg(see_all)::boolean
       OR c.assignee_user_id = sqlc.arg(viewer_id)::bigint
       OR c.assignee_team_id = ANY(sqlc.arg(viewer_team_ids)::bigint[])
       OR (c.assignee_user_id IS NULL AND c.assignee_team_id IS NULL)
       OR EXISTS (SELECT 1 FROM conversation_participants vp
                  WHERE vp.organization_id = c.organization_id AND vp.conversation_id = c.id
                    AND vp.user_id = sqlc.arg(viewer_id)::bigint))
ORDER BY w.created_at DESC, w.conversation_id DESC
LIMIT sqlc.arg(limit_count);
