DELETE FROM uptime_monitors WHERE kind = 'heartbeat';
ALTER TABLE uptime_monitors
    DROP CONSTRAINT uptime_monitors_heartbeat_check,
    DROP COLUMN last_ping_at,
    DROP COLUMN heartbeat_since,
    DROP COLUMN heartbeat_secret_hash,
    DROP COLUMN kind;
