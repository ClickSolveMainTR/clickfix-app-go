-- MCF-2: Messora channel connections.

-- name: InsertMessoraOAuthState :exec
INSERT INTO messora_oauth_states (state_hash, organization_id, user_id, terms_accepted_at, expires_at)
VALUES ($1, $2, $3, $4, $5);

-- name: ClaimMessoraOAuthState :one
-- Single use: the first callback with the state takes it.
UPDATE messora_oauth_states SET used_at = NOW()
WHERE state_hash = $1 AND used_at IS NULL AND expires_at > NOW()
RETURNING *;

-- name: DeleteExpiredMessoraOAuthStates :execrows
DELETE FROM messora_oauth_states WHERE expires_at < NOW() - INTERVAL '1 day';

-- name: InsertMessoraConnection :one
INSERT INTO messora_connections (uuid, organization_id, channel_instance_id, connection_id, workspace_id, workspace_name,
    api_base, scopes, status, settings_version, terms_accepted_at, created_by)
VALUES (sqlc.arg(uuid), sqlc.arg(organization_id), sqlc.arg(channel_instance_id), sqlc.arg(connection_id), sqlc.arg(workspace_id),
    sqlc.arg(workspace_name), sqlc.arg(api_base), sqlc.arg(scopes), 'pending', sqlc.arg(settings_version), sqlc.arg(terms_accepted_at),
    sqlc.narg(created_by))
RETURNING *;

-- name: GetMessoraConnectionByUUID :one
-- Webhooks address a connection by its uuid only; the signature is checked
-- with the connection's own secret afterwards.
SELECT * FROM messora_connections WHERE uuid = $1;

-- name: GetMessoraConnectionForOrg :one
SELECT * FROM messora_connections WHERE organization_id = $1 AND uuid = $2;

-- name: LockMessoraConnection :one
SELECT * FROM messora_connections WHERE id = $1 FOR UPDATE;

-- name: ListMessoraConnections :many
SELECT * FROM messora_connections
WHERE organization_id = $1 AND (status <> 'disconnected' OR disconnected_at > NOW() - INTERVAL '30 days')
ORDER BY created_at DESC, id DESC;

-- name: ListMessoraConnectionsToRevoke :many
SELECT * FROM messora_connections WHERE organization_id = $1 AND status <> 'disconnected' ORDER BY id;

-- name: ListStaleMessoraPending :many
-- Contract §2: a connection not activated within 30 minutes is dropped.
SELECT * FROM messora_connections
WHERE status = 'pending' AND created_at < sqlc.arg(before)::timestamptz
ORDER BY id LIMIT 100;

-- name: ListMessoraSettingsDue :many
-- Contract §5: GET /connection once an hour.
SELECT * FROM messora_connections
WHERE status = 'active' AND (settings_checked_at IS NULL OR settings_checked_at < sqlc.arg(before)::timestamptz)
ORDER BY settings_checked_at NULLS FIRST, id LIMIT 100;

-- name: SetMessoraWebhookEndpoint :exec
UPDATE messora_connections SET webhook_endpoint_id = $2 WHERE id = $1;

-- name: SetMessoraSettingsVersion :exec
UPDATE messora_connections SET settings_version = sqlc.arg(settings_version), settings_checked_at = NOW() WHERE id = sqlc.arg(id);

-- name: TouchMessoraSettingsChecked :exec
UPDATE messora_connections SET settings_checked_at = NOW() WHERE id = $1;

-- name: ActivateMessoraConnection :one
UPDATE messora_connections SET status = 'active', activated_at = NOW(), disconnect_reason = ''
WHERE id = $1 AND status = 'pending'
RETURNING *;

-- name: ListMessoraReplaced :many
-- The organization's other active connections to the same workspace: an
-- activated reconnect replaces them (contract §1).
SELECT * FROM messora_connections
WHERE organization_id = $1 AND workspace_id = $2 AND status = 'active' AND id <> $3
FOR UPDATE;

-- name: DisconnectMessoraConnection :one
UPDATE messora_connections SET status = 'disconnected', disconnect_reason = sqlc.arg(reason)::text, disconnected_at = NOW()
WHERE id = sqlc.arg(id) AND status <> 'disconnected'
RETURNING *;

-- name: UpsertMessoraNumber :one
INSERT INTO messora_numbers (connection_id, organization_id, phone_number_id, display_phone_number, verified_name, ai_replies, automations)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (connection_id, phone_number_id) DO UPDATE SET
    display_phone_number = EXCLUDED.display_phone_number,
    verified_name = EXCLUDED.verified_name,
    ai_replies = EXCLUDED.ai_replies,
    automations = EXCLUDED.automations
RETURNING *;

-- name: DeleteMessoraNumbersExcept :exec
-- Numbers no longer open to the connection lose all visibility.
DELETE FROM messora_numbers WHERE connection_id = sqlc.arg(connection_id) AND NOT (phone_number_id = ANY(sqlc.arg(keep)::uuid[]));

-- name: ActivateMessoraNumbers :execrows
-- A number already open to another active connection stays closed here
-- (the unique index guards the race between two transactions).
UPDATE messora_numbers n SET active = TRUE
WHERE n.connection_id = $1 AND NOT n.active
  AND NOT EXISTS (SELECT 1 FROM messora_numbers o WHERE o.phone_number_id = n.phone_number_id AND o.active AND o.id <> n.id);

-- name: DeactivateMessoraNumbers :exec
UPDATE messora_numbers SET active = FALSE WHERE connection_id = $1 AND active;

-- name: ListMessoraNumbers :many
SELECT * FROM messora_numbers WHERE connection_id = $1 ORDER BY display_phone_number, id;

-- name: ListMessoraNumbersForOrg :many
SELECT * FROM messora_numbers WHERE organization_id = $1 ORDER BY connection_id, display_phone_number, id;

-- name: GetActiveMessoraNumber :one
SELECT * FROM messora_numbers WHERE connection_id = $1 AND phone_number_id = $2 AND active;

-- name: ClaimMessoraWebhookEvent :execrows
INSERT INTO messora_webhook_events (event_id, connection_id, event_type) VALUES ($1, $2, $3)
ON CONFLICT (event_id) DO NOTHING;

-- name: ReleaseMessoraWebhookEvent :exec
DELETE FROM messora_webhook_events WHERE event_id = $1;

-- name: PurgeMessoraWebhookEvents :execrows
DELETE FROM messora_webhook_events WHERE received_at < sqlc.arg(before)::timestamptz;

-- name: SetMessoraChannelStatus :exec
-- The connection's channel instance follows its state (pending = paused).
UPDATE channel_instances SET status = sqlc.arg(status)::text,
    last_error = CASE WHEN sqlc.arg(error)::text <> '' THEN sqlc.arg(error)::text ELSE last_error END,
    last_error_at = CASE WHEN sqlc.arg(error)::text <> '' THEN NOW() ELSE last_error_at END
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND deleted_at IS NULL;

-- MCF-3: conversations and contacts.

-- name: GetMessoraConnectionByInstance :one
SELECT * FROM messora_connections
WHERE organization_id = $1 AND channel_instance_id = $2 AND status = 'active';

-- name: GetMessoraNumberForOrg :one
SELECT * FROM messora_numbers
WHERE organization_id = $1 AND connection_id = $2 AND phone_number_id = $3 AND active;

-- name: UpsertMessoraConversation :exec
-- Records which number and contact a Messora conversation belongs to.
INSERT INTO messora_conversations (connection_id, conversation_id, organization_id, phone_number_id, contact_id)
VALUES ($1, $2, $3, $4, sqlc.narg(contact_id))
ON CONFLICT (connection_id, conversation_id) DO UPDATE SET
    contact_id = COALESCE(EXCLUDED.contact_id, messora_conversations.contact_id),
    updated_at = NOW()
WHERE messora_conversations.organization_id = EXCLUDED.organization_id;

-- name: SetMessoraConversationPaused :exec
-- A newer automatic_replies_changed (or our own pause) wins; an older one
-- arriving late is ignored.
INSERT INTO messora_conversations (connection_id, conversation_id, organization_id, phone_number_id, paused, paused_changed_at)
VALUES ($1, $2, $3, $4, $5, sqlc.arg(changed_at))
ON CONFLICT (connection_id, conversation_id) DO UPDATE SET
    paused = EXCLUDED.paused, paused_changed_at = EXCLUDED.paused_changed_at, updated_at = NOW()
WHERE messora_conversations.organization_id = EXCLUDED.organization_id
  AND (messora_conversations.paused_changed_at IS NULL OR messora_conversations.paused_changed_at <= EXCLUDED.paused_changed_at);

-- name: GetMessoraConversation :one
SELECT * FROM messora_conversations
WHERE organization_id = $1 AND connection_id = $2 AND conversation_id = $3;

-- name: SetMessoraContactOptedOut :exec
INSERT INTO messora_contacts (connection_id, contact_id, organization_id, opted_out, opted_changed_at)
VALUES ($1, $2, $3, $4, sqlc.arg(changed_at))
ON CONFLICT (connection_id, contact_id) DO UPDATE SET
    opted_out = EXCLUDED.opted_out, opted_changed_at = EXCLUDED.opted_changed_at, updated_at = NOW()
WHERE messora_contacts.organization_id = EXCLUDED.organization_id
  AND (messora_contacts.opted_changed_at IS NULL OR messora_contacts.opted_changed_at <= EXCLUDED.opted_changed_at);

-- name: GetMessoraContactOptedOut :one
SELECT COALESCE((SELECT opted_out FROM messora_contacts
  WHERE organization_id = $1 AND connection_id = $2 AND contact_id = $3), FALSE)::boolean AS opted_out;

-- name: DeleteMessoraContact :exec
DELETE FROM messora_contacts WHERE organization_id = $1 AND connection_id = $2 AND contact_id = $3;

-- name: MessoraSendContext :one
-- What a send needs from ClickFix: who wrote the message and the last
-- Messora message id ClickFix has seen in the conversation (sent as
-- if_last_message_id, contract v1 §4).
SELECT m.id, m.sender_type, c.external_thread_id,
       COALESCE(u.uuid::text, '')::text AS sender_uuid,
       COALESCE(TRIM(u.name || ' ' || u.surname), '')::text AS sender_name,
       COALESCE((SELECT p.external_id FROM messages p
         WHERE p.organization_id = m.organization_id AND p.conversation_id = m.conversation_id
           AND p.id <> m.id AND p.external_id IS NOT NULL AND p.deleted_at IS NULL AND NOT p.private
         ORDER BY p.created_at DESC, p.id DESC LIMIT 1), '')::text AS last_external_id
FROM messages m
JOIN conversations c ON c.organization_id = m.organization_id AND c.id = m.conversation_id
LEFT JOIN users u ON u.id = m.sender_user_id
WHERE m.organization_id = $1 AND m.uuid = $2;

-- name: MessoraMessageExists :one
SELECT EXISTS (SELECT 1 FROM messages
  WHERE organization_id = $1 AND channel_instance_id = $2 AND external_id = $3)::boolean AS found;
