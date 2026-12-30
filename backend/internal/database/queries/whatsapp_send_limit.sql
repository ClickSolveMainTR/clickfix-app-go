-- CF-175: monthly sending limit per WhatsApp number (migration 000314).

-- name: EnsureWhatsAppSendCount :exec
INSERT INTO whatsapp_send_counts (organization_id, channel_instance_id, period_start)
VALUES (@organization_id, @channel_instance_id, @period_start)
ON CONFLICT (channel_instance_id, period_start) DO NOTHING;

-- name: LockWhatsAppSendCount :one
SELECT used, reserved FROM whatsapp_send_counts
WHERE organization_id = @organization_id AND channel_instance_id = @channel_instance_id AND period_start = @period_start
FOR UPDATE;

-- name: GetWhatsAppSendCount :one
SELECT COALESCE((
    SELECT used + reserved FROM whatsapp_send_counts
    WHERE organization_id = @organization_id AND channel_instance_id = @channel_instance_id AND period_start = @period_start
), 0)::bigint AS total;

-- name: GetWhatsAppSendReservation :one
SELECT * FROM whatsapp_send_reservations
WHERE organization_id = @organization_id AND message_id = @message_id
FOR UPDATE;

-- name: UpsertWhatsAppSendReservation :exec
INSERT INTO whatsapp_send_reservations (message_id, organization_id, channel_instance_id, period_start, state)
VALUES (@message_id, @organization_id, @channel_instance_id, @period_start, 'reserved')
ON CONFLICT (message_id) DO UPDATE SET
    channel_instance_id = EXCLUDED.channel_instance_id,
    period_start = EXCLUDED.period_start,
    state = 'reserved',
    updated_at = now();

-- name: AdjustWhatsAppSendCount :exec
UPDATE whatsapp_send_counts SET
    used = GREATEST(used + @used_delta::int, 0),
    reserved = GREATEST(reserved + @reserved_delta::int, 0),
    updated_at = now()
WHERE organization_id = @organization_id AND channel_instance_id = @channel_instance_id AND period_start = @period_start;

-- name: CountWhatsAppSendReservation :one
-- Moves a reservation to counted once the provider accepted the message.
UPDATE whatsapp_send_reservations SET state = 'counted', updated_at = now()
WHERE organization_id = @organization_id AND message_id = @message_id AND state = 'reserved'
RETURNING channel_instance_id, period_start;

-- name: ReleaseWhatsAppSendReservation :one
-- Gives back a reservation or a counted message (failed send, rejected by
-- Meta later). Returns the state it had, so the caller fixes the right column;
-- a second release finds no row and changes nothing.
WITH old AS (
    SELECT r.message_id, r.state FROM whatsapp_send_reservations r
    WHERE r.organization_id = @organization_id AND r.message_id = @message_id AND r.state IN ('reserved', 'counted')
    FOR UPDATE
)
UPDATE whatsapp_send_reservations w SET state = 'released', updated_at = now()
FROM old WHERE w.message_id = old.message_id
RETURNING w.channel_instance_id, w.period_start, old.state AS previous_state;
