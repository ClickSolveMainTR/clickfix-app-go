-- name: ChatCreateThread :one
INSERT INTO internal_threads(organization_id,kind,title,direct_key,conversation_id,created_by) VALUES($1,$2,$3,$4,$5,$6)
ON CONFLICT(organization_id,direct_key) DO UPDATE SET direct_key=excluded.direct_key RETURNING *;
-- name: ChatAddMember :exec
INSERT INTO internal_thread_members(organization_id,thread_id,user_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING;
-- name: ChatGetThread :one
SELECT t.* FROM internal_threads t WHERE t.organization_id=$1 AND t.uuid=$2 AND t.kind<>'channel' AND EXISTS(SELECT 1 FROM internal_thread_members m WHERE m.organization_id=t.organization_id AND m.thread_id=t.id AND m.user_id=$3) FOR UPDATE;
-- name: ChatListThreads :many
SELECT t.uuid,t.kind,t.title,t.closed_at,t.updated_at,
 -- A direct chat has no title; it is named after the other person.
 COALESCE((SELECT trim(u.name||' '||u.surname) FROM internal_thread_members o JOIN users u ON u.id=o.user_id
   WHERE t.kind='direct' AND o.organization_id=t.organization_id AND o.thread_id=t.id AND o.user_id<>$2 LIMIT 1),'')::text AS peer_name,
 (SELECT count(*) FROM internal_messages x WHERE x.organization_id=t.organization_id AND x.thread_id=t.id AND x.deleted_at IS NULL AND x.created_at>COALESCE(m.last_read_at,'epoch'))::bigint AS unread
FROM internal_threads t JOIN internal_thread_members m ON m.organization_id=t.organization_id AND m.thread_id=t.id
WHERE t.organization_id=$1 AND m.user_id=$2 AND t.kind<>'channel' ORDER BY t.created_at DESC,t.id DESC LIMIT $3 OFFSET $4;
-- name: ChatThreadMembers :many
SELECT u.id,u.uuid FROM internal_thread_members m JOIN users u ON u.id=m.user_id
JOIN organization_members om ON om.organization_id=m.organization_id AND om.user_id=m.user_id
WHERE m.organization_id=$1 AND m.thread_id=$2 AND u.status='active' ORDER BY u.id;
-- name: ChatMessages :many
SELECT x.uuid,x.body,x.is_ai,x.client_id,x.created_at,u.uuid AS sender_uuid,
 (SELECT count(*) FROM internal_messages c WHERE c.organization_id=x.organization_id AND c.parent_id=x.id AND c.deleted_at IS NULL)::bigint AS reply_count
FROM internal_messages x JOIN users u ON u.id=x.sender_id WHERE x.organization_id=$1 AND x.thread_id=$2 AND x.parent_id IS NULL ORDER BY x.id DESC LIMIT $3 OFFSET $4;
-- name: ChatMessageByUUID :one
SELECT id, uuid, sender_id, deleted_at FROM internal_messages
WHERE organization_id = sqlc.arg(organization_id) AND thread_id = sqlc.arg(thread_id) AND uuid = sqlc.arg(uuid);

-- name: ChatRootMessage :one
SELECT id,deleted_at FROM internal_messages WHERE organization_id=$1 AND thread_id=$2 AND uuid=$3 AND parent_id IS NULL;
-- name: ChatReplies :many
SELECT x.uuid,x.body,x.is_ai,x.client_id,x.created_at,u.uuid AS sender_uuid FROM internal_messages x JOIN users u ON u.id=x.sender_id
WHERE x.organization_id=sqlc.arg(organization_id) AND x.thread_id=sqlc.arg(thread_id) AND x.parent_id=sqlc.arg(parent_id)::bigint AND x.deleted_at IS NULL ORDER BY x.id DESC LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);
-- name: ChatPost :one
INSERT INTO internal_messages(organization_id,thread_id,sender_id,body,client_id,is_ai,parent_id) VALUES(sqlc.arg(organization_id),sqlc.arg(thread_id),sqlc.arg(sender_id),sqlc.arg(body),sqlc.arg(client_id),sqlc.arg(is_ai),sqlc.narg(parent_id))
ON CONFLICT(organization_id,thread_id,client_id) DO UPDATE SET client_id=excluded.client_id
RETURNING *;
-- name: ChatTouch :exec
UPDATE internal_threads SET updated_at=now() WHERE organization_id=$1 AND id=$2;
-- name: ChatRead :exec
UPDATE internal_thread_members SET last_read_at=now() WHERE organization_id=$1 AND thread_id=$2 AND user_id=$3;
-- name: ChatClose :exec
UPDATE internal_threads SET closed_at=now() WHERE organization_id=$1 AND id=$2;
-- name: ChatCountThreads :one
SELECT count(*) FROM internal_threads t JOIN internal_thread_members m ON m.organization_id=t.organization_id AND m.thread_id=t.id WHERE t.organization_id=$1 AND m.user_id=$2 AND t.kind<>'channel';
