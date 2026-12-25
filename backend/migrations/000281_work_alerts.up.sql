-- TMS-86: alarms about suspicious access, made from the append-only audit log.
-- A job reads the new records of every organization and counts them by person.

-- What an organization changed; a rule without a row has the defaults of the
-- code. broken_chain has no row: it cannot be changed.
CREATE TABLE work_alert_rules (
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    rule            TEXT        NOT NULL CHECK (rule IN ('audit_export', 'audit_read', 'mass_grant', 'mass_delete')),
    enabled         BOOLEAN     NOT NULL,
    threshold       INT         NOT NULL CHECK (threshold BETWEEN 1 AND 1000),
    window_minutes  INT         NOT NULL CHECK (window_minutes BETWEEN 1 AND 1440),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, rule)
);
CREATE TRIGGER trg_work_alert_rules_updated_at BEFORE UPDATE ON work_alert_rules
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE work_alerts (
    id              BIGSERIAL PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    rule            TEXT        NOT NULL CHECK (rule IN ('audit_export', 'audit_read', 'mass_grant', 'mass_delete', 'broken_chain')),
    -- As in work_audit_events, without a foreign key: the alarm outlives the
    -- account. Empty for broken_chain.
    actor_type      TEXT        NULL CHECK (actor_type IN ('user', 'agent', 'customer')),
    actor_id        BIGINT      NULL,
    -- The counted records of the log.
    first_seq       BIGINT      NULL,
    last_seq        BIGINT      NULL,
    first_at        TIMESTAMPTZ NULL,
    last_at         TIMESTAMPTZ NULL,
    event_count     BIGINT      NOT NULL DEFAULT 0,
    broken_seq      BIGINT      NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    acknowledged_at TIMESTAMPTZ NULL,
    acknowledged_by BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT chk_work_alerts_subject CHECK (
        (rule = 'broken_chain' AND broken_seq IS NOT NULL AND actor_type IS NULL AND actor_id IS NULL AND last_seq IS NULL)
        OR (rule <> 'broken_chain' AND broken_seq IS NULL AND actor_type IS NOT NULL AND actor_id IS NOT NULL
            AND first_seq IS NOT NULL AND last_seq IS NOT NULL AND first_at IS NOT NULL AND last_at IS NOT NULL)
    )
);
CREATE INDEX idx_work_alerts_organization ON work_alerts (organization_id, id DESC);
CREATE INDEX idx_work_alerts_subject ON work_alerts (organization_id, rule, actor_type, actor_id, id DESC);

-- How far the job has read each log.
CREATE TABLE work_alert_cursors (
    organization_id BIGINT PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    seq             BIGINT NOT NULL
);
-- What happened before this migration raises no alarm.
INSERT INTO work_alert_cursors (organization_id, seq)
SELECT h.organization_id, h.seq FROM work_audit_heads h JOIN organizations o ON o.id = h.organization_id;

CREATE INDEX idx_work_audit_events_created ON work_audit_events (organization_id, created_at);
