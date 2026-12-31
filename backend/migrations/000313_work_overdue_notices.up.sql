-- CF-297: an overdue task is told to its managers at once. An organization
-- turns it on; until then nothing is sent and nothing is kept.
CREATE TABLE work_overdue_settings (
    organization_id BIGINT      PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    enabled         BOOLEAN     NOT NULL DEFAULT false,
    updated_by      BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER trg_work_overdue_settings_updated_at BEFORE UPDATE ON work_overdue_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- A task is told once for each due date it missed: moving the date arms it
-- again.
CREATE TABLE work_task_overdue_notices (
    organization_id BIGINT      NOT NULL,
    task_id         BIGINT      NOT NULL,
    due_date        DATE        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, task_id, due_date),
    CONSTRAINT fk_work_task_overdue_notices_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE
);

-- The job looks for the unfinished tasks whose due date passed.
CREATE INDEX idx_work_tasks_due ON work_tasks (organization_id, due_date)
    WHERE deleted_at IS NULL AND due_date IS NOT NULL;
