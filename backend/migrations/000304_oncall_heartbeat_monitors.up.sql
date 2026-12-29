-- Heartbeat monitors (TMS-60): a service that is not reachable over HTTP calls
-- ClickFix instead, and silence is the outage.
ALTER TABLE uptime_monitors
    ADD COLUMN kind                  TEXT        NOT NULL DEFAULT 'http' CHECK (kind IN ('http', 'heartbeat')),
    ADD COLUMN heartbeat_secret_hash BYTEA       NULL,
    -- The silence is counted from here while no ping has arrived yet.
    ADD COLUMN heartbeat_since       TIMESTAMPTZ NULL,
    ADD COLUMN last_ping_at          TIMESTAMPTZ NULL,
    ADD CONSTRAINT uptime_monitors_heartbeat_check
        CHECK (kind <> 'heartbeat' OR (heartbeat_secret_hash IS NOT NULL AND heartbeat_since IS NOT NULL));
