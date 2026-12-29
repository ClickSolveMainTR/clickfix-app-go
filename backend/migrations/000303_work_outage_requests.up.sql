-- Requests opened for outages (TMS-59). A row of the settings turns it on for a
-- project: a request is a conversation, which needs an inbox and a contact.
CREATE TABLE work_outage_settings (
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    inbox_id        BIGINT      NOT NULL,
    contact_id      BIGINT      NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, project_id),
    FOREIGN KEY (organization_id, project_id) REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, inbox_id) REFERENCES channel_instances (organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, contact_id) REFERENCES contacts (organization_id, id) ON DELETE CASCADE
);

-- One open request per monitor: further deliveries of the same outage find it.
CREATE TABLE work_monitor_outages (
    id              BIGSERIAL   PRIMARY KEY,
    organization_id BIGINT      NOT NULL,
    monitor_id      BIGINT      NOT NULL,
    conversation_id BIGINT      NOT NULL,
    opened_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at     TIMESTAMPTZ NULL,
    FOREIGN KEY (organization_id, monitor_id) REFERENCES work_environment_monitors (organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, conversation_id) REFERENCES conversations (organization_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_work_monitor_outages_open ON work_monitor_outages (organization_id, monitor_id) WHERE resolved_at IS NULL;
