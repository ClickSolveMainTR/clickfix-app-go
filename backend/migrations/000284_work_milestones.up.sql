-- Milestones of a project (TMS-33). Progress is counted from the tasks, so
-- nothing about it is stored.
CREATE TABLE work_milestones (
    id              BIGSERIAL     PRIMARY KEY,
    uuid            UUID          NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT        NOT NULL,
    project_id      BIGINT        NOT NULL,
    name            VARCHAR(120)  NOT NULL,
    description     VARCHAR(1000) NOT NULL DEFAULT '',
    due_date        DATE          NULL,
    created_by      BIGINT        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_milestones_project_id UNIQUE (organization_id, project_id, id),
    CONSTRAINT chk_work_milestones_name CHECK (length(btrim(name)) > 0),
    CONSTRAINT fk_work_milestones_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_milestones_project ON work_milestones (organization_id, project_id, due_date);
CREATE TRIGGER trg_work_milestones_updated BEFORE UPDATE ON work_milestones
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE work_tasks ADD COLUMN milestone_id BIGINT NULL;
-- The milestone is one of the same project.
ALTER TABLE work_tasks ADD CONSTRAINT fk_work_tasks_milestone FOREIGN KEY (organization_id, project_id, milestone_id)
    REFERENCES work_milestones (organization_id, project_id, id) DEFERRABLE INITIALLY DEFERRED;
CREATE INDEX idx_work_tasks_milestone ON work_tasks (organization_id, milestone_id) WHERE milestone_id IS NOT NULL;
