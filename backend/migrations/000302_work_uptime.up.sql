-- Uptime Kuma receiver (TMS-58): the webhook of a project, the current state of
-- its monitors and the changes of that state.
CREATE TABLE work_uptime_webhooks (
    id               BIGSERIAL    PRIMARY KEY,
    uuid             UUID         NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id  BIGINT       NOT NULL,
    project_id       BIGINT       NOT NULL,
    secret_hash      BYTEA        NOT NULL,
    last_delivery_at TIMESTAMPTZ  NULL,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    UNIQUE (organization_id, project_id),
    FOREIGN KEY (organization_id, project_id) REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);

ALTER TABLE work_environment_monitors
    ADD COLUMN last_up         BOOLEAN     NULL,
    ADD COLUMN last_checked_at TIMESTAMPTZ NULL;

CREATE TABLE work_monitor_events (
    id              BIGSERIAL    PRIMARY KEY,
    uuid            UUID         NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT       NOT NULL,
    monitor_id      BIGINT       NOT NULL,
    up              BOOLEAN      NOT NULL,
    message         VARCHAR(500) NOT NULL DEFAULT '',
    occurred_at     TIMESTAMPTZ  NOT NULL,
    FOREIGN KEY (organization_id, monitor_id) REFERENCES work_environment_monitors (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_monitor_events_monitor ON work_monitor_events (organization_id, monitor_id, occurred_at DESC);
