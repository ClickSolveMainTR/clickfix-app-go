-- Work management chat channels (TMS-39). Every query is scoped by organization_id.

-- name: CreateWorkChannelThread :one
INSERT INTO internal_threads (organization_id, kind, title, created_by)
VALUES (sqlc.arg(organization_id), 'channel', sqlc.arg(title), sqlc.arg(created_by))
RETURNING *;

-- name: InsertWorkChannelForDepartment :one
INSERT INTO work_channels (organization_id, thread_id, department_id, announcement)
VALUES (sqlc.arg(organization_id), sqlc.arg(thread_id), sqlc.arg(department_id), sqlc.arg(announcement))
ON CONFLICT (organization_id, department_id, announcement) WHERE department_id IS NOT NULL DO NOTHING
RETURNING *;

-- name: InsertWorkChannelForTeam :one
INSERT INTO work_channels (organization_id, thread_id, team_id, announcement)
VALUES (sqlc.arg(organization_id), sqlc.arg(thread_id), sqlc.arg(team_id), sqlc.arg(announcement))
ON CONFLICT (organization_id, team_id, announcement) WHERE team_id IS NOT NULL DO NOTHING
RETURNING *;

-- name: InsertWorkChannelForProject :one
INSERT INTO work_channels (organization_id, thread_id, project_id, announcement)
VALUES (sqlc.arg(organization_id), sqlc.arg(thread_id), sqlc.arg(project_id), sqlc.arg(announcement))
ON CONFLICT (organization_id, project_id, announcement) WHERE project_id IS NOT NULL DO NOTHING
RETURNING *;

-- name: GetWorkChannelByDepartment :one
SELECT c.id, c.organization_id, c.thread_id, c.department_id, c.team_id, c.project_id,
       c.created_at, c.updated_at,
       t.uuid AS thread_uuid, t.title, t.closed_at, t.created_at AS thread_created_at, t.updated_at AS thread_updated_at
FROM work_channels c
JOIN internal_threads t ON t.organization_id = c.organization_id AND t.id = c.thread_id
WHERE c.organization_id = sqlc.arg(organization_id)
  AND c.department_id = sqlc.arg(department_id)
  AND c.announcement = sqlc.arg(announcement)
  AND t.kind = 'channel';

-- name: GetWorkChannelByTeam :one
SELECT c.id, c.organization_id, c.thread_id, c.department_id, c.team_id, c.project_id,
       c.created_at, c.updated_at,
       t.uuid AS thread_uuid, t.title, t.closed_at, t.created_at AS thread_created_at, t.updated_at AS thread_updated_at
FROM work_channels c
JOIN internal_threads t ON t.organization_id = c.organization_id AND t.id = c.thread_id
WHERE c.organization_id = sqlc.arg(organization_id)
  AND c.team_id = sqlc.arg(team_id)
  AND c.announcement = sqlc.arg(announcement)
  AND t.kind = 'channel';

-- name: GetWorkChannelByProject :one
SELECT c.id, c.organization_id, c.thread_id, c.department_id, c.team_id, c.project_id,
       c.created_at, c.updated_at,
       t.uuid AS thread_uuid, t.title, t.closed_at, t.created_at AS thread_created_at, t.updated_at AS thread_updated_at
FROM work_channels c
JOIN internal_threads t ON t.organization_id = c.organization_id AND t.id = c.thread_id
WHERE c.organization_id = sqlc.arg(organization_id)
  AND c.project_id = sqlc.arg(project_id)
  AND c.announcement = sqlc.arg(announcement)
  AND t.kind = 'channel';

-- name: GetWorkChannelByUUID :one
SELECT c.id, c.organization_id, c.thread_id, c.department_id, c.team_id, c.project_id, c.announcement,
       c.created_at, c.updated_at,
       t.uuid AS thread_uuid, t.title, t.closed_at, t.created_at AS thread_created_at, t.updated_at AS thread_updated_at
FROM work_channels c
JOIN internal_threads t ON t.organization_id = c.organization_id AND t.id = c.thread_id
WHERE c.organization_id = sqlc.arg(organization_id)
  AND t.uuid = sqlc.arg(uuid)
  AND t.kind = 'channel';

-- name: ListWorkChannels :many
-- department_ids, team_ids and project_ids are the scopes the caller is a member of / can view.
SELECT t.uuid, t.title, t.created_at, t.updated_at, c.announcement,
       COALESCE(c.department_id, c.team_id, c.project_id)::bigint AS scope_id,
       CASE
           WHEN c.department_id IS NOT NULL THEN 'department'
           WHEN c.team_id IS NOT NULL THEN 'team'
           ELSE 'project'
       END::text AS scope,
       COALESCE(d.uuid, tm.uuid, p.uuid)::uuid AS scope_uuid,
       COALESCE(d.name, tm.name, p.name)::text AS scope_name,
       (SELECT count(*) FROM internal_messages m
        WHERE m.organization_id = t.organization_id
          AND m.thread_id = t.id
          AND m.deleted_at IS NULL
          AND m.sender_id <> sqlc.arg(user_id)
          AND m.created_at > COALESCE(r.last_read_at, 'epoch'::timestamptz))::bigint AS unread
FROM work_channels c
JOIN internal_threads t ON t.organization_id = c.organization_id AND t.id = c.thread_id
LEFT JOIN departments d ON d.organization_id = c.organization_id AND d.id = c.department_id
LEFT JOIN teams tm ON tm.organization_id = c.organization_id AND tm.id = c.team_id
LEFT JOIN work_projects p ON p.organization_id = c.organization_id AND p.id = c.project_id
LEFT JOIN work_channel_reads r ON r.organization_id = t.organization_id AND r.thread_id = t.id AND r.user_id = sqlc.arg(user_id)
WHERE c.organization_id = sqlc.arg(organization_id)
  AND t.kind = 'channel'
  AND (
      c.department_id = ANY(sqlc.arg(department_ids)::bigint[])
      OR c.team_id = ANY(sqlc.arg(team_ids)::bigint[])
      OR c.project_id = ANY(sqlc.arg(project_ids)::bigint[])
      -- A manager reads and writes the announcements without being a member.
      OR (c.announcement AND (
          c.department_id = ANY(sqlc.arg(managed_department_ids)::bigint[])
          OR c.team_id = ANY(sqlc.arg(managed_team_ids)::bigint[])
          OR c.project_id = ANY(sqlc.arg(managed_project_ids)::bigint[])
      ))
  )
ORDER BY t.updated_at DESC, t.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkChannels :one
SELECT COUNT(*)::bigint
FROM work_channels c
JOIN internal_threads t ON t.organization_id = c.organization_id AND t.id = c.thread_id
WHERE c.organization_id = sqlc.arg(organization_id)
  AND t.kind = 'channel'
  AND (
      c.department_id = ANY(sqlc.arg(department_ids)::bigint[])
      OR c.team_id = ANY(sqlc.arg(team_ids)::bigint[])
      OR c.project_id = ANY(sqlc.arg(project_ids)::bigint[])
      -- A manager reads and writes the announcements without being a member.
      OR (c.announcement AND (
          c.department_id = ANY(sqlc.arg(managed_department_ids)::bigint[])
          OR c.team_id = ANY(sqlc.arg(managed_team_ids)::bigint[])
          OR c.project_id = ANY(sqlc.arg(managed_project_ids)::bigint[])
      ))
  );

-- name: ListWorkChannelMessages :many
-- The main stream: replies are counted on their message. A deleted message
-- stays while it has replies.
SELECT x.uuid, x.body, x.is_ai, x.client_id, x.created_at, x.edited_at, x.deleted_at, u.uuid AS sender_uuid,
       (SELECT count(*) FROM internal_messages c WHERE c.organization_id = x.organization_id AND c.parent_id = x.id AND c.deleted_at IS NULL)::bigint AS reply_count
FROM internal_messages x
JOIN users u ON u.id = x.sender_id
WHERE x.organization_id = sqlc.arg(organization_id)
  AND x.thread_id = sqlc.arg(thread_id)
  AND x.parent_id IS NULL
  AND (x.deleted_at IS NULL OR (SELECT count(*) FROM internal_messages c WHERE c.organization_id = x.organization_id AND c.parent_id = x.id AND c.deleted_at IS NULL) > 0)
ORDER BY x.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkChannelMessages :one
SELECT COUNT(*)::bigint
FROM internal_messages x
WHERE x.organization_id = sqlc.arg(organization_id)
  AND x.thread_id = sqlc.arg(thread_id)
  AND x.parent_id IS NULL
  AND (x.deleted_at IS NULL OR (SELECT count(*) FROM internal_messages c WHERE c.organization_id = x.organization_id AND c.parent_id = x.id AND c.deleted_at IS NULL) > 0);

-- name: GetWorkChannelRootMessage :one
-- A message that replies can hang on, deleted or not.
SELECT id, deleted_at FROM internal_messages
WHERE organization_id = sqlc.arg(organization_id) AND thread_id = sqlc.arg(thread_id)
  AND uuid = sqlc.arg(uuid) AND parent_id IS NULL;

-- name: ListWorkChannelReplies :many
SELECT x.uuid, x.body, x.is_ai, x.client_id, x.created_at, x.edited_at, u.uuid AS sender_uuid
FROM internal_messages x
JOIN users u ON u.id = x.sender_id
WHERE x.organization_id = sqlc.arg(organization_id)
  AND x.thread_id = sqlc.arg(thread_id)
  AND x.parent_id = sqlc.arg(parent_id)::bigint
  AND x.deleted_at IS NULL
ORDER BY x.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkChannelReplies :one
SELECT COUNT(*)::bigint FROM internal_messages x
WHERE x.organization_id = sqlc.arg(organization_id) AND x.thread_id = sqlc.arg(thread_id)
  AND x.parent_id = sqlc.arg(parent_id)::bigint AND x.deleted_at IS NULL;

-- name: PostWorkChannelMessage :one
INSERT INTO internal_messages (organization_id, thread_id, sender_id, body, client_id, is_ai, parent_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(thread_id), sqlc.arg(sender_id), sqlc.arg(body), sqlc.arg(client_id), false, sqlc.narg(parent_id))
ON CONFLICT (organization_id, thread_id, client_id) DO UPDATE SET client_id = excluded.client_id
RETURNING id, uuid, organization_id, thread_id, sender_id,
          CASE WHEN deleted_at IS NULL THEN body ELSE '' END AS body,
          client_id, is_ai, created_at, edited_at, deleted_at, parent_id;

-- name: GetWorkChannelMessageByUUID :one
SELECT id, uuid, organization_id, thread_id, sender_id,
       CASE WHEN deleted_at IS NULL THEN body ELSE '' END AS body,
       client_id, is_ai, created_at, edited_at, deleted_at, parent_id
FROM internal_messages
WHERE organization_id = sqlc.arg(organization_id)
  AND thread_id = sqlc.arg(thread_id)
  AND uuid = sqlc.arg(uuid)
  AND deleted_at IS NULL;

-- name: EditWorkChannelMessage :one
UPDATE internal_messages
SET body = sqlc.arg(body),
    edited_at = now()
WHERE organization_id = sqlc.arg(organization_id)
  AND thread_id = sqlc.arg(thread_id)
  AND uuid = sqlc.arg(uuid)
  AND sender_id = sqlc.arg(sender_id)
  AND deleted_at IS NULL
RETURNING id, uuid, organization_id, thread_id, sender_id, body, client_id, is_ai, created_at, edited_at, deleted_at, parent_id;

-- name: DeleteWorkChannelMessage :one
UPDATE internal_messages
SET deleted_at = now(),
    body = ''
WHERE organization_id = sqlc.arg(organization_id)
  AND thread_id = sqlc.arg(thread_id)
  AND uuid = sqlc.arg(uuid)
  AND sender_id = sqlc.arg(sender_id)
  AND deleted_at IS NULL
RETURNING id, uuid, organization_id, thread_id, sender_id, created_at, edited_at, deleted_at;

-- name: TouchWorkChannelThread :exec
UPDATE internal_threads
SET updated_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: MarkWorkChannelRead :exec
INSERT INTO work_channel_reads (organization_id, thread_id, user_id, last_read_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(thread_id), sqlc.arg(user_id), now())
ON CONFLICT (organization_id, thread_id, user_id) DO UPDATE
    SET last_read_at = GREATEST(work_channel_reads.last_read_at, EXCLUDED.last_read_at);

-- name: ListAvailableWorkChannelScopes :many
-- Chat channels the caller can open as a member and announcement channels as a
-- manager.
SELECT s.scope, s.uuid, s.name, s.announcement::boolean AS announcement
FROM (
    SELECT 'department'::text AS scope, d.uuid, d.name, k.announcement
    FROM departments d
    CROSS JOIN (SELECT false AS announcement UNION ALL SELECT true) AS k
    WHERE d.organization_id = sqlc.arg(organization_id)
      AND d.id = ANY(CASE WHEN k.announcement THEN sqlc.arg(managed_department_ids)::bigint[] ELSE sqlc.arg(department_ids)::bigint[] END)
      AND NOT EXISTS (
          SELECT 1 FROM work_channels c
          WHERE c.organization_id = d.organization_id AND c.department_id = d.id AND c.announcement = k.announcement
      )
    UNION ALL
    SELECT 'team'::text AS scope, t.uuid, t.name, k.announcement
    FROM teams t
    CROSS JOIN (SELECT false AS announcement UNION ALL SELECT true) AS k
    WHERE t.organization_id = sqlc.arg(organization_id)
      AND t.id = ANY(CASE WHEN k.announcement THEN sqlc.arg(managed_team_ids)::bigint[] ELSE sqlc.arg(team_ids)::bigint[] END)
      AND NOT EXISTS (
          SELECT 1 FROM work_channels c
          WHERE c.organization_id = t.organization_id AND c.team_id = t.id AND c.announcement = k.announcement
      )
    UNION ALL
    SELECT 'project'::text AS scope, p.uuid, p.name, k.announcement
    FROM work_projects p
    CROSS JOIN (SELECT false AS announcement UNION ALL SELECT true) AS k
    WHERE p.organization_id = sqlc.arg(organization_id)
      AND p.id = ANY(CASE WHEN k.announcement THEN sqlc.arg(managed_project_ids)::bigint[] ELSE sqlc.arg(project_ids)::bigint[] END)
      AND p.archived_at IS NULL
      AND NOT EXISTS (
          SELECT 1 FROM work_channels c
          WHERE c.organization_id = p.organization_id AND c.project_id = p.id AND c.announcement = k.announcement
      )
) s
ORDER BY s.announcement, s.scope, lower(s.name), s.uuid;

-- name: ListWorkOrganizationMemberIDs :many
-- Who an announcement can be for; the caller keeps those of its channel.
SELECT m.user_id FROM organization_members m
JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL AND u.status = 'active'
WHERE m.organization_id = sqlc.arg(organization_id)
ORDER BY m.user_id;
