-- Requests of the work management module (TMS-46): conversations that belong
-- to a project.

-- name: ListWorkRequests :many
-- The requests of a project the viewer also sees in the inbox: the team
-- visibility rule of queries/conversations.sql. With conversation_id only that one.
SELECT r.conversation_id, c.uuid, c.number, c.subject, c.status AS conversation_status, c.priority, c.channel_type,
       c.created_at, c.last_message_at,
       s.uuid AS status_uuid, s.name AS status_name, s.color AS status_color, s.category AS status_category,
       k.uuid AS category_uuid, k.name AS category_name, k.color AS category_color,
       ct.uuid AS contact_uuid, ct.name AS contact_name,
       co.uuid AS company_uuid, co.name AS company_name,
       u.uuid AS assignee_uuid, u.name AS assignee_name, u.surname AS assignee_surname,
       d.uuid AS department_uuid, d.name AS department_name, d.color AS department_color,
       tasks.total AS tasks_total, tasks.done AS tasks_done, tasks.cancelled AS tasks_cancelled
FROM work_requests r
JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id AND c.deleted_at IS NULL AND c.merged_into_id IS NULL
JOIN contacts ct ON ct.organization_id = c.organization_id AND ct.id = c.contact_id
JOIN work_config_items s ON s.organization_id = r.organization_id AND s.id = work_request_status(r.organization_id, r.project_id, r.status_id, c.status)
LEFT JOIN work_config_items k ON k.organization_id = r.organization_id AND k.id = r.category_id
LEFT JOIN companies co ON co.organization_id = c.organization_id AND co.id = c.company_id AND co.deleted_at IS NULL
LEFT JOIN users u ON u.id = c.assignee_user_id
LEFT JOIN departments d ON d.organization_id = c.organization_id AND d.id = c.department_id
CROSS JOIN LATERAL ( -- all of them, also those the viewer does not see (TMS-51)
    SELECT count(*) AS total, count(*) FILTER (WHERE i.category = 'done') AS done, count(*) FILTER (WHERE i.category = 'cancelled') AS cancelled
    FROM work_request_tasks l
    JOIN work_tasks t ON t.organization_id = l.organization_id AND t.id = l.task_id AND t.deleted_at IS NULL
    JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.status_id
    WHERE l.organization_id = r.organization_id AND l.conversation_id = r.conversation_id) tasks
WHERE r.organization_id = sqlc.arg(organization_id) AND r.project_id = sqlc.arg(project_id)
  AND (sqlc.narg(conversation_id)::bigint IS NULL OR r.conversation_id = sqlc.narg(conversation_id)::bigint)
  AND (sqlc.arg(see_all)::boolean
       OR c.assignee_user_id = sqlc.arg(viewer_id)::bigint
       OR c.assignee_team_id = ANY(sqlc.arg(viewer_team_ids)::bigint[])
       OR (c.assignee_user_id IS NULL AND c.assignee_team_id IS NULL)
       OR EXISTS (SELECT 1 FROM conversation_participants vp
                  WHERE vp.organization_id = c.organization_id AND vp.conversation_id = c.id
                    AND vp.user_id = sqlc.arg(viewer_id)::bigint))
  AND (cardinality(sqlc.arg(statuses)::uuid[]) = 0 OR s.uuid = ANY(sqlc.arg(statuses)::uuid[]))
  AND (cardinality(sqlc.arg(categories)::uuid[]) = 0 OR k.uuid = ANY(sqlc.arg(categories)::uuid[]))
  AND (sqlc.arg(q)::text = '' OR strpos(lower(c.subject), lower(sqlc.arg(q)::text)) > 0
       OR strpos(lower(ct.name), lower(sqlc.arg(q)::text)) > 0 OR c.number::text = ltrim(sqlc.arg(q)::text, '#'))
ORDER BY c.last_message_at DESC, c.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkRequests :one
-- The total of ListWorkRequests.
SELECT count(*)
FROM work_requests r
JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id AND c.deleted_at IS NULL AND c.merged_into_id IS NULL
JOIN contacts ct ON ct.organization_id = c.organization_id AND ct.id = c.contact_id
JOIN work_config_items s ON s.organization_id = r.organization_id AND s.id = work_request_status(r.organization_id, r.project_id, r.status_id, c.status)
LEFT JOIN work_config_items k ON k.organization_id = r.organization_id AND k.id = r.category_id
WHERE r.organization_id = sqlc.arg(organization_id) AND r.project_id = sqlc.arg(project_id)
  AND (sqlc.arg(see_all)::boolean
       OR c.assignee_user_id = sqlc.arg(viewer_id)::bigint
       OR c.assignee_team_id = ANY(sqlc.arg(viewer_team_ids)::bigint[])
       OR (c.assignee_user_id IS NULL AND c.assignee_team_id IS NULL)
       OR EXISTS (SELECT 1 FROM conversation_participants vp
                  WHERE vp.organization_id = c.organization_id AND vp.conversation_id = c.id
                    AND vp.user_id = sqlc.arg(viewer_id)::bigint))
  AND (cardinality(sqlc.arg(statuses)::uuid[]) = 0 OR s.uuid = ANY(sqlc.arg(statuses)::uuid[]))
  AND (cardinality(sqlc.arg(categories)::uuid[]) = 0 OR k.uuid = ANY(sqlc.arg(categories)::uuid[]))
  AND (sqlc.arg(q)::text = '' OR strpos(lower(c.subject), lower(sqlc.arg(q)::text)) > 0
       OR strpos(lower(ct.name), lower(sqlc.arg(q)::text)) > 0 OR c.number::text = ltrim(sqlc.arg(q)::text, '#'));

-- name: GetWorkRequest :one
SELECT * FROM work_requests
WHERE organization_id = sqlc.arg(organization_id) AND conversation_id = sqlc.arg(conversation_id);

-- name: SetWorkRequestProject :exec
-- Links a conversation or moves it to another project. The status starts over:
-- it belongs to the project.
INSERT INTO work_requests (organization_id, conversation_id, project_id, category_id, linked_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(conversation_id), sqlc.arg(project_id), sqlc.narg(category_id), sqlc.narg(linked_by))
ON CONFLICT (conversation_id) DO UPDATE SET
    project_id = EXCLUDED.project_id, category_id = EXCLUDED.category_id, linked_by = EXCLUDED.linked_by, status_id = NULL
WHERE work_requests.organization_id = EXCLUDED.organization_id;

-- name: UpdateWorkRequest :exec
UPDATE work_requests SET status_id = sqlc.narg(status_id), category_id = sqlc.narg(category_id)
WHERE organization_id = sqlc.arg(organization_id) AND conversation_id = sqlc.arg(conversation_id);

-- name: DeleteWorkRequest :execrows
DELETE FROM work_requests
WHERE organization_id = sqlc.arg(organization_id) AND conversation_id = sqlc.arg(conversation_id);

-- name: MoveWorkRequestItems :exec
-- After the set that counts for the projects changed: requests go to the item
-- with the same name (and state), else they have none of their own.
UPDATE work_requests r SET
    status_id = CASE WHEN sqlc.arg(kind)::text = 'request_status' THEN (
        SELECT n.id FROM work_config_items n
        JOIN work_config_items o ON o.organization_id = n.organization_id AND o.id = r.status_id
        WHERE n.organization_id = r.organization_id AND n.id = ANY(sqlc.arg(item_ids)::bigint[])
          AND lower(n.name) = lower(o.name) AND n.category = o.category LIMIT 1) ELSE r.status_id END,
    category_id = CASE WHEN sqlc.arg(kind)::text = 'request_category' THEN (
        SELECT n.id FROM work_config_items n
        JOIN work_config_items o ON o.organization_id = n.organization_id AND o.id = r.category_id
        WHERE n.organization_id = r.organization_id AND n.id = ANY(sqlc.arg(item_ids)::bigint[])
          AND lower(n.name) = lower(o.name) LIMIT 1) ELSE r.category_id END
WHERE r.organization_id = sqlc.arg(organization_id) AND r.project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND NOT CASE sqlc.arg(kind)::text WHEN 'request_status' THEN r.status_id ELSE r.category_id END = ANY(sqlc.arg(item_ids)::bigint[]);

-- name: CopyWorkRequest :exec
-- A merge (then DeleteWorkRequest) or a split: the other conversation joins the
-- project unless it is a request already.
INSERT INTO work_requests (organization_id, conversation_id, project_id, status_id, category_id, linked_by)
SELECT r.organization_id, sqlc.arg(into_id)::bigint, r.project_id, r.status_id, r.category_id, r.linked_by
FROM work_requests r
WHERE r.organization_id = sqlc.arg(organization_id) AND r.conversation_id = sqlc.arg(from_id)
ON CONFLICT (conversation_id) DO NOTHING;

-- name: ListWorkPortalProjects :many
-- The projects of a customer.
SELECT p.uuid, p.name, (CASE WHEN a.role = 'all' THEN 'all' ELSE pc.role END)::text AS role, (p.archived_at IS NOT NULL)::boolean AS archived
FROM work_project_customers pc
JOIN work_portal_accounts a ON a.organization_id = pc.organization_id AND a.id = pc.account_id AND a.status = 'active'
JOIN work_projects p ON p.organization_id = pc.organization_id AND p.id = pc.project_id
WHERE pc.organization_id = sqlc.arg(organization_id) AND pc.account_id = sqlc.arg(account_id) AND pc.accepted_at IS NOT NULL
ORDER BY lower(p.name), p.id;

-- name: GetWorkPortalProjectID :one
SELECT p.id FROM work_projects p
JOIN work_project_customers pc ON pc.organization_id = p.organization_id AND pc.project_id = p.id
WHERE p.organization_id = sqlc.arg(organization_id) AND p.uuid = sqlc.arg(uuid)
  AND pc.account_id = sqlc.arg(account_id) AND pc.accepted_at IS NOT NULL;

-- name: ListWorkPortalRequests :many
-- Only what a customer may know. The last activity and the preview of the
-- conversation are left out: internal work moves them too.
SELECT c.id, c.uuid, c.number, c.subject, c.created_at, p.uuid AS project_uuid, p.name AS project_name,
       s.name AS status_name, s.color AS status_color, s.category AS status_category,
       k.name AS category_name, k.color AS category_color, ct.name AS contact_name,
       (a.contact_id = c.contact_id)::boolean AS own
FROM work_portal_visible_requests v
JOIN work_portal_accounts a ON a.organization_id = v.organization_id AND a.id = v.account_id
JOIN work_requests r ON r.organization_id = v.organization_id AND r.conversation_id = v.conversation_id
JOIN work_projects p ON p.organization_id = v.organization_id AND p.id = v.project_id
JOIN conversations c ON c.organization_id = v.organization_id AND c.id = v.conversation_id
JOIN contacts ct ON ct.organization_id = c.organization_id AND ct.id = c.contact_id
JOIN work_config_items s ON s.organization_id = r.organization_id AND s.id = work_request_status(r.organization_id, r.project_id, r.status_id, c.status)
LEFT JOIN work_config_items k ON k.organization_id = r.organization_id AND k.id = r.category_id
WHERE v.organization_id = sqlc.arg(organization_id) AND v.account_id = sqlc.arg(account_id)
  AND (sqlc.narg(project_id)::bigint IS NULL OR v.project_id = sqlc.narg(project_id)::bigint)
  AND (sqlc.narg(uuid)::uuid IS NULL OR c.uuid = sqlc.narg(uuid)::uuid)
ORDER BY c.created_at DESC, c.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkPortalRequests :one
SELECT count(*) FROM work_portal_visible_requests v
WHERE v.organization_id = sqlc.arg(organization_id) AND v.account_id = sqlc.arg(account_id) AND v.project_id = sqlc.arg(project_id);

-- name: ListWorkPortalMessages :many
-- The messages of a request a customer sees, newest first.
SELECT m.uuid, m.direction, m.content, m.created_at, m.edited_at, ct.name AS contact_name
FROM work_portal_visible_messages v
JOIN conversations c ON c.organization_id = v.organization_id AND c.id = v.conversation_id
JOIN messages m ON m.organization_id = v.organization_id AND m.id = v.message_id
LEFT JOIN contacts ct ON ct.organization_id = m.organization_id AND ct.id = m.sender_contact_id
WHERE v.organization_id = sqlc.arg(organization_id) AND v.account_id = sqlc.arg(account_id) AND c.uuid = sqlc.arg(uuid)
ORDER BY m.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: GetWorkPortalConversationID :one
-- The conversation of a request a customer sees, and may answer.
SELECT v.conversation_id FROM work_portal_visible_requests v
JOIN conversations c ON c.organization_id = v.organization_id AND c.id = v.conversation_id
WHERE v.organization_id = sqlc.arg(organization_id) AND v.account_id = sqlc.arg(account_id) AND c.uuid = sqlc.arg(uuid);

-- name: GetWorkPortalMessageFile :one
-- A file of a message a customer sees.
SELECT f.uuid FROM work_portal_visible_messages v
JOIN conversations c ON c.organization_id = v.organization_id AND c.id = v.conversation_id
JOIN messages m ON m.organization_id = v.organization_id AND m.id = v.message_id
JOIN attachments f ON f.organization_id = v.organization_id AND f.owner_type = 'message' AND f.owner_id = m.uuid
WHERE v.organization_id = sqlc.arg(organization_id) AND v.account_id = sqlc.arg(account_id) AND c.uuid = sqlc.arg(uuid)
  AND f.uuid = sqlc.arg(file_uuid) AND f.deleted_at IS NULL AND f.scan_status <> 'infected';
