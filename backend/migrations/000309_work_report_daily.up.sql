-- TMS-78: what the reports read. One row per project, day (UTC) and status
-- category, written by the hourly refresh; past days stay as they were. The
-- department is not kept: it is the one that owns the project when read.
CREATE TABLE work_report_daily (
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    day             DATE        NOT NULL,
    category        TEXT        NOT NULL CHECK (category IN ('todo', 'in_progress', 'in_review', 'done', 'cancelled')),
    tasks           BIGINT      NOT NULL,
    -- Kept whatever the project measures; points and time are never turned
    -- into one another.
    points          BIGINT      NOT NULL,
    seconds         BIGINT      NOT NULL,
    refreshed_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, project_id, day, category),
    CONSTRAINT fk_work_report_daily_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
