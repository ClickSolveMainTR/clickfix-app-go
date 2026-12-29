-- Files of tasks (TMS-25): attachments whose owner_type is work_task. The
-- attachments module writes the rows and keeps the bytes.

-- name: ListWorkTaskAttachments :many
-- Newest first. With uuid only that file.
SELECT a.uuid, a.filename, a.content_type, a.size_bytes, a.scan_status, a.uploaded_by, a.created_at,
       (a.thumb_key IS NOT NULL)::boolean AS has_thumbnail,
       u.uuid AS uploader_uuid, u.name AS uploader_name, u.surname AS uploader_surname
FROM attachments a
LEFT JOIN users u ON u.id = a.uploaded_by
WHERE a.organization_id = sqlc.arg(organization_id) AND a.owner_type = 'work_task' AND a.owner_id = sqlc.arg(task_uuid)::uuid
  AND a.deleted_at IS NULL
  AND (sqlc.narg(uuid)::uuid IS NULL OR a.uuid = sqlc.narg(uuid)::uuid)
ORDER BY a.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkTaskAttachments :one
SELECT COUNT(*)::bigint FROM attachments
WHERE organization_id = sqlc.arg(organization_id) AND owner_type = 'work_task' AND owner_id = sqlc.arg(task_uuid)::uuid
  AND deleted_at IS NULL;

-- name: DeleteWorkTaskAttachments :many
-- The files of deleted tasks; the caller removes the bytes after the commit.
UPDATE attachments SET deleted_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND owner_type = 'work_task' AND owner_id = ANY(sqlc.arg(task_uuids)::uuid[])
  AND deleted_at IS NULL
RETURNING *;
