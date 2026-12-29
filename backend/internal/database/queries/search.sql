-- Search index sources (CF-45). Each query walks one table in id order
-- (keyset: after_id, row_limit) across all organizations for the bulk
-- reindex, or returns the one row named by uuid for an incremental upsert.
-- Every row carries organization_id: the index filters on it.

-- name: SearchConversationDocs :many
SELECT c.id, c.uuid, c.organization_id, c.number, c.subject, c.status, c.priority, c.channel_type,
       c.last_message_preview,
       ct.name AS contact_name, ct.email AS contact_email, ct.phone AS contact_phone,
       COALESCE(co.name, '')::text AS company_name,
       COALESCE(inst.name, '')::text AS inbox_name,
       COALESCE((SELECT string_agg(t.name, ' ' ORDER BY lower(t.name)) FROM conversation_tags x
                 JOIN tags t ON t.organization_id = x.organization_id AND t.id = x.tag_id
                 WHERE x.conversation_id = c.id), '')::text AS tag_names
FROM conversations c
JOIN contacts ct ON ct.organization_id = c.organization_id AND ct.id = c.contact_id
LEFT JOIN companies co ON co.organization_id = c.organization_id AND co.id = c.company_id
LEFT JOIN channel_instances inst ON inst.organization_id = c.organization_id AND inst.id = c.channel_instance_id
WHERE c.deleted_at IS NULL
  AND c.id > sqlc.arg(after_id)::bigint
  AND (sqlc.narg(uuid)::uuid IS NULL OR c.uuid = sqlc.narg(uuid)::uuid)
ORDER BY c.id
LIMIT sqlc.arg(row_limit);

-- name: SearchMessageDocs :many
-- Timeline events and empty messages are not indexed. content is cut to
-- max_content characters: hits link to the conversation, the snippet only
-- needs the start of a long message.
SELECT m.id, m.uuid, m.organization_id, m.direction, m.kind, m.private, m.created_at,
       left(m.content, sqlc.arg(max_content)::int)::text AS content,
       c.uuid AS conversation_uuid, c.number AS conversation_number, c.subject AS conversation_subject,
       ct.name AS contact_name,
       COALESCE(trim(u.name || ' ' || u.surname), '')::text AS sender_user_name
FROM messages m
JOIN conversations c ON c.organization_id = m.organization_id AND c.id = m.conversation_id
JOIN contacts ct ON ct.organization_id = c.organization_id AND ct.id = c.contact_id
LEFT JOIN users u ON u.id = m.sender_user_id
WHERE m.deleted_at IS NULL
  AND c.deleted_at IS NULL
  AND m.kind <> 'event'
  AND m.content <> ''
  AND m.id > sqlc.arg(after_id)::bigint
  AND (sqlc.narg(uuid)::uuid IS NULL OR m.uuid = sqlc.narg(uuid)::uuid)
ORDER BY m.id
LIMIT sqlc.arg(row_limit);

-- name: SearchContactDocs :many
-- Merged (CF-84) and deleted contacts are not indexed.
SELECT ct.id, ct.uuid, ct.organization_id, ct.name, ct.email, ct.phone,
       COALESCE(co.name, '')::text AS company_name
FROM contacts ct
LEFT JOIN companies co ON co.organization_id = ct.organization_id AND co.id = ct.company_id
WHERE ct.deleted_at IS NULL
  AND ct.merged_into_id IS NULL
  AND ct.id > sqlc.arg(after_id)::bigint
  AND (sqlc.narg(uuid)::uuid IS NULL OR ct.uuid = sqlc.narg(uuid)::uuid)
ORDER BY ct.id
LIMIT sqlc.arg(row_limit);

-- name: SearchCompanyDocs :many
SELECT co.id, co.uuid, co.organization_id, co.name, co.domain
FROM companies co
WHERE co.deleted_at IS NULL
  AND co.id > sqlc.arg(after_id)::bigint
  AND (sqlc.narg(uuid)::uuid IS NULL OR co.uuid = sqlc.narg(uuid)::uuid)
ORDER BY co.id
LIMIT sqlc.arg(row_limit);

-- name: SearchWorkProjectDocs :many
-- Archived projects can still be read, so they are indexed (TMS-76).
SELECT p.id, p.uuid, p.organization_id, p.key, p.name, left(p.description, sqlc.arg(max_content)::int)::text AS description
FROM work_projects p
WHERE p.id > sqlc.arg(after_id)::bigint
  AND (sqlc.narg(uuid)::uuid IS NULL OR p.uuid = sqlc.narg(uuid)::uuid)
ORDER BY p.id
LIMIT sqlc.arg(row_limit);

-- name: SearchWorkTaskDocs :many
-- With project_uuid only the tasks of that project (TMS-76). People, statuses
-- and labels are left out: the index would have to follow their every change.
SELECT t.id, t.uuid, t.organization_id, t.project_id, t.number, t.title,
       left(t.description, sqlc.arg(max_content)::int)::text AS description,
       p.key AS project_key, p.name AS project_name
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
WHERE t.deleted_at IS NULL
  AND t.id > sqlc.arg(after_id)::bigint
  AND (sqlc.narg(uuid)::uuid IS NULL OR t.uuid = sqlc.narg(uuid)::uuid)
  AND (sqlc.narg(project_uuid)::uuid IS NULL OR p.uuid = sqlc.narg(project_uuid)::uuid)
ORDER BY t.id
LIMIT sqlc.arg(row_limit);

-- name: SearchWorkRequestDocs :many
-- Requests of projects (TMS-77). With project_uuid only those of that project.
SELECT c.id, c.uuid, r.organization_id, r.project_id, c.number, c.subject,
       ct.name AS contact_name, p.name AS project_name
FROM work_requests r
JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id AND c.deleted_at IS NULL AND c.merged_into_id IS NULL
JOIN contacts ct ON ct.organization_id = c.organization_id AND ct.id = c.contact_id
JOIN work_projects p ON p.organization_id = r.organization_id AND p.id = r.project_id
WHERE c.id > sqlc.arg(after_id)::bigint
  AND (sqlc.narg(uuid)::uuid IS NULL OR c.uuid = sqlc.narg(uuid)::uuid)
  AND (sqlc.narg(project_uuid)::uuid IS NULL OR p.uuid = sqlc.narg(project_uuid)::uuid)
ORDER BY c.id
LIMIT sqlc.arg(row_limit);

-- name: SearchWorkPageDocs :many
-- Personal notes (personal) or wiki pages (TMS-77). The trash is left out.
-- With uuids only those pages, with project_uuid only the wiki of that project.
SELECT w.id, w.uuid, w.organization_id, w.owner_user_id, w.department_id, w.project_id, w.title,
       left(w.body, sqlc.arg(max_content)::int)::text AS body,
       COALESCE(d.name, p.name, '')::text AS space_name,
       d.uuid AS department_uuid, p.uuid AS project_uuid
FROM work_pages w
LEFT JOIN departments d ON d.organization_id = w.organization_id AND d.id = w.department_id
LEFT JOIN work_projects p ON p.organization_id = w.organization_id AND p.id = w.project_id
WHERE w.deleted_at IS NULL
  AND (w.owner_user_id IS NOT NULL) = sqlc.arg(personal)::boolean
  AND w.id > sqlc.arg(after_id)::bigint
  AND (sqlc.narg(uuids)::uuid[] IS NULL OR w.uuid = ANY(sqlc.narg(uuids)::uuid[]))
  AND (sqlc.narg(project_uuid)::uuid IS NULL OR p.uuid = sqlc.narg(project_uuid)::uuid)
ORDER BY w.id
LIMIT sqlc.arg(row_limit);

-- name: ListWorkPageBranch :many
-- The page and everything below it, the trash included (TMS-77).
WITH RECURSIVE branch AS (
    SELECT w.organization_id, w.id, w.uuid FROM work_pages w
    WHERE w.organization_id = sqlc.arg(organization_id) AND w.uuid = sqlc.arg(uuid)
    UNION
    SELECT c.organization_id, c.id, c.uuid FROM work_pages c
    JOIN branch b ON c.organization_id = b.organization_id AND c.parent_id = b.id
)
SELECT uuid FROM branch;

-- name: SearchWorkMessageDocs :many
-- Messages of work management channels (TMS-77); direct and group chats are
-- not part of it.
SELECT m.id, m.uuid, m.organization_id, t.uuid AS channel_uuid,
       left(m.body, sqlc.arg(max_content)::int)::text AS body,
       COALESCE(d.name, tm.name, p.name, t.title)::text AS channel_name
FROM internal_messages m
JOIN internal_threads t ON t.organization_id = m.organization_id AND t.id = m.thread_id AND t.kind = 'channel'
JOIN work_channels c ON c.organization_id = t.organization_id AND c.thread_id = t.id
LEFT JOIN departments d ON d.organization_id = c.organization_id AND d.id = c.department_id
LEFT JOIN teams tm ON tm.organization_id = c.organization_id AND tm.id = c.team_id
LEFT JOIN work_projects p ON p.organization_id = c.organization_id AND p.id = c.project_id
WHERE m.deleted_at IS NULL
  AND m.id > sqlc.arg(after_id)::bigint
  AND (sqlc.narg(uuid)::uuid IS NULL OR m.uuid = sqlc.narg(uuid)::uuid)
ORDER BY m.id
LIMIT sqlc.arg(row_limit);

-- name: ListWorkSearchHits :many
-- Where the records of the hits stand now (TMS-77), for the last check before
-- they are shown. A record that is gone has no row.
SELECT 'work_projects'::text AS spec, p.uuid, p.id::bigint AS project_id, 0::bigint AS department_id, 0::bigint AS owner_user_id,
       '00000000-0000-0000-0000-000000000000'::uuid AS channel_uuid
FROM work_projects p
WHERE p.organization_id = sqlc.arg(organization_id) AND p.uuid = ANY(sqlc.arg(uuids)::uuid[])
UNION ALL
SELECT 'work_tasks', t.uuid, t.project_id, 0, 0, '00000000-0000-0000-0000-000000000000'::uuid
FROM work_tasks t
WHERE t.organization_id = sqlc.arg(organization_id) AND t.uuid = ANY(sqlc.arg(uuids)::uuid[]) AND t.deleted_at IS NULL
UNION ALL
SELECT 'work_requests', c.uuid, r.project_id, 0, 0, '00000000-0000-0000-0000-000000000000'::uuid
FROM work_requests r
JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id AND c.deleted_at IS NULL AND c.merged_into_id IS NULL
WHERE r.organization_id = sqlc.arg(organization_id) AND c.uuid = ANY(sqlc.arg(uuids)::uuid[])
UNION ALL
SELECT CASE WHEN w.owner_user_id IS NULL THEN 'work_pages' ELSE 'work_notes' END, w.uuid,
       COALESCE(w.project_id, 0), COALESCE(w.department_id, 0), COALESCE(w.owner_user_id, 0), '00000000-0000-0000-0000-000000000000'::uuid
FROM work_pages w
WHERE w.organization_id = sqlc.arg(organization_id) AND w.uuid = ANY(sqlc.arg(uuids)::uuid[]) AND w.deleted_at IS NULL
UNION ALL
SELECT 'work_messages', m.uuid, 0, 0, 0, t.uuid
FROM internal_messages m
JOIN internal_threads t ON t.organization_id = m.organization_id AND t.id = m.thread_id AND t.kind = 'channel'
WHERE m.organization_id = sqlc.arg(organization_id) AND m.uuid = ANY(sqlc.arg(uuids)::uuid[]) AND m.deleted_at IS NULL;
