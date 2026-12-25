-- Time tracking of work management (TMS-31). A row without ended_at is a
-- running timer; a person has at most one per organization.
CREATE TABLE work_time_entries (
    id              BIGSERIAL    PRIMARY KEY,
    uuid            UUID         NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT       NOT NULL,
    project_id      BIGINT       NOT NULL,
    task_id         BIGINT       NOT NULL,
    user_id         BIGINT       NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    started_at      TIMESTAMPTZ  NOT NULL,
    ended_at        TIMESTAMPTZ  NULL,
    note            VARCHAR(500) NOT NULL DEFAULT '',
    manual          BOOLEAN      NOT NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT chk_work_time_entries_range CHECK (ended_at >= started_at),
    CONSTRAINT fk_work_time_entries_task FOREIGN KEY (organization_id, project_id, task_id)
        REFERENCES work_tasks (organization_id, project_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_work_time_entries_running ON work_time_entries (organization_id, user_id) WHERE ended_at IS NULL;
CREATE INDEX idx_work_time_entries_task ON work_time_entries (organization_id, project_id, task_id, started_at);
CREATE INDEX idx_work_time_entries_user ON work_time_entries (organization_id, user_id, started_at);
CREATE TRIGGER trg_work_time_entries_updated BEFORE UPDATE ON work_time_entries
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Time tracking joins the estimation measures of TMS-30.
ALTER TABLE work_projects DROP CONSTRAINT work_projects_estimation_measure_check;
ALTER TABLE work_projects ADD CONSTRAINT work_projects_estimation_measure_check
    CHECK (estimation_measure IN ('none', 'story_points', 'time_tracking'));
ALTER TABLE work_department_settings DROP CONSTRAINT work_department_settings_estimation_measure_check;
ALTER TABLE work_department_settings ADD CONSTRAINT work_department_settings_estimation_measure_check
    CHECK (estimation_measure IN ('none', 'story_points', 'time_tracking'));
