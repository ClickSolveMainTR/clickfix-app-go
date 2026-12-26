-- Files of chat messages (TMS-41): attachments whose owner_type is
-- chat_message and owner_id the message. The attachments module writes the
-- rows and keeps the bytes; the chat that holds the message decides who reads.

-- name: ListChatFiles :many
SELECT uuid, owner_id, filename, content_type, size_bytes, scan_status FROM attachments
WHERE organization_id = sqlc.arg(organization_id) AND owner_type = 'chat_message'
  AND owner_id = ANY(sqlc.arg(message_uuids)::uuid[]) AND deleted_at IS NULL
ORDER BY id;

-- name: DeleteChatFiles :many
-- The files of deleted messages; the caller removes the bytes after the commit.
UPDATE attachments SET deleted_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND owner_type = 'chat_message'
  AND owner_id = ANY(sqlc.arg(message_uuids)::uuid[]) AND deleted_at IS NULL
RETURNING *;

-- name: ListExpiredChannelFiles :many
-- Files of channel messages past their retention period.
SELECT a.* FROM attachments a
JOIN internal_messages m ON m.organization_id = a.organization_id AND m.uuid = a.owner_id
JOIN internal_threads h ON h.organization_id = m.organization_id AND h.id = m.thread_id AND h.kind = 'channel'
WHERE a.organization_id = sqlc.arg(organization_id) AND a.owner_type = 'chat_message'
  AND m.created_at < sqlc.arg(before)::timestamptz
ORDER BY a.id LIMIT sqlc.arg(limit_count);

-- name: DropAttachmentRows :exec
-- After their bytes are gone.
DELETE FROM attachments WHERE organization_id = sqlc.arg(organization_id) AND id = ANY(sqlc.arg(ids)::bigint[]);
