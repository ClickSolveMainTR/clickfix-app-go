-- Monitors of a project environment (TMS-57). A link is either an HTTP monitor
-- of ClickFix or the name of a monitor in Uptime Kuma, whose webhook (TMS-58)
-- is matched by it.
CREATE TABLE work_environment_monitors (
    id                BIGSERIAL    PRIMARY KEY,
    uuid              UUID         NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id   BIGINT       NOT NULL,
    project_id        BIGINT       NOT NULL,
    environment_id    BIGINT       NOT NULL,
    provider          TEXT         NOT NULL CHECK (provider IN ('clickfix', 'uptime_kuma')),
    uptime_monitor_id BIGINT       NULL,
    external_name     VARCHAR(200) NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),
    UNIQUE (organization_id, id),
    FOREIGN KEY (organization_id, project_id) REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, environment_id) REFERENCES work_project_environments (organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, uptime_monitor_id) REFERENCES uptime_monitors (organization_id, id) ON DELETE CASCADE,
    CHECK (CASE provider
               WHEN 'clickfix' THEN uptime_monitor_id IS NOT NULL AND external_name = ''
               ELSE uptime_monitor_id IS NULL AND length(btrim(external_name)) > 0
           END)
);
CREATE UNIQUE INDEX uq_work_environment_monitors_clickfix
    ON work_environment_monitors (organization_id, environment_id, uptime_monitor_id) WHERE provider = 'clickfix';
-- A delivery of Uptime Kuma names the monitor only: one environment a project.
CREATE UNIQUE INDEX uq_work_environment_monitors_external
    ON work_environment_monitors (organization_id, project_id, lower(external_name)) WHERE provider = 'uptime_kuma';
CREATE INDEX idx_work_environment_monitors_project ON work_environment_monitors (organization_id, project_id);
