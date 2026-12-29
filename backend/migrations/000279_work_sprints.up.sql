-- Sprints of a project (TMS-32).
CREATE TABLE work_sprints (
    id              BIGSERIAL    PRIMARY KEY,
    uuid            UUID         NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT       NOT NULL,
    project_id      BIGINT       NOT NULL,
    name            VARCHAR(120) NOT NULL,
    goal            VARCHAR(1000) NOT NULL DEFAULT '',
    start_date      DATE         NOT NULL,
    end_date        DATE         NOT NULL,
    status          TEXT         NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'active', 'closed')),
    closed_at       TIMESTAMPTZ  NULL,
    created_by      BIGINT       NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_sprints_project_id UNIQUE (organization_id, project_id, id),
    CONSTRAINT chk_work_sprints_name CHECK (length(btrim(name)) > 0),
    CONSTRAINT chk_work_sprints_dates CHECK (start_date <= end_date),
    CONSTRAINT chk_work_sprints_closed CHECK ((status = 'closed') = (closed_at IS NOT NULL)),
    CONSTRAINT fk_work_sprints_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_work_sprints_active ON work_sprints (organization_id, project_id) WHERE status = 'active';
CREATE INDEX idx_work_sprints_project ON work_sprints (organization_id, project_id, start_date);
CREATE TRIGGER trg_work_sprints_updated BEFORE UPDATE ON work_sprints
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE work_tasks ADD COLUMN sprint_id BIGINT NULL;
-- The sprint is one of the same project.
ALTER TABLE work_tasks ADD CONSTRAINT fk_work_tasks_sprint FOREIGN KEY (organization_id, project_id, sprint_id)
    REFERENCES work_sprints (organization_id, project_id, id) DEFERRABLE INITIALLY DEFERRED;
CREATE INDEX idx_work_tasks_sprint ON work_tasks (organization_id, sprint_id) WHERE sprint_id IS NOT NULL;

-- What a task counted for in a sprint from a moment on: the burndown is replayed
-- from these rows. A trigger writes them, so that no way of changing a task is missed.
CREATE TABLE work_sprint_log (
    id              BIGSERIAL   PRIMARY KEY,
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    sprint_id       BIGINT      NOT NULL,
    task_id         BIGINT      NOT NULL,
    in_scope        BOOLEAN     NOT NULL,
    done            BOOLEAN     NOT NULL,
    points          INTEGER     NOT NULL,
    at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_work_sprint_log_sprint FOREIGN KEY (organization_id, project_id, sprint_id)
        REFERENCES work_sprints (organization_id, project_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_sprint_log_task FOREIGN KEY (organization_id, project_id, task_id)
        REFERENCES work_tasks (organization_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_sprint_log_sprint ON work_sprint_log (organization_id, sprint_id, id);

CREATE FUNCTION work_sprint_log_task() RETURNS trigger AS $$
DECLARE
    category TEXT;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.sprint_id IS NOT NULL AND OLD.sprint_id IS DISTINCT FROM NEW.sprint_id THEN
        INSERT INTO work_sprint_log (organization_id, project_id, sprint_id, task_id, in_scope, done, points)
        VALUES (OLD.organization_id, OLD.project_id, OLD.sprint_id, OLD.id, FALSE, FALSE, 0);
    END IF;
    IF NEW.sprint_id IS NULL THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' AND OLD.sprint_id IS NOT DISTINCT FROM NEW.sprint_id AND OLD.status_id = NEW.status_id
        AND OLD.story_points IS NOT DISTINCT FROM NEW.story_points AND OLD.deleted_at IS NOT DISTINCT FROM NEW.deleted_at THEN
        RETURN NULL;
    END IF;
    SELECT i.category INTO category FROM work_config_items i
    WHERE i.organization_id = NEW.organization_id AND i.id = NEW.status_id;
    INSERT INTO work_sprint_log (organization_id, project_id, sprint_id, task_id, in_scope, done, points)
    VALUES (NEW.organization_id, NEW.project_id, NEW.sprint_id, NEW.id,
            NEW.deleted_at IS NULL AND category IS DISTINCT FROM 'cancelled',
            category IS NOT DISTINCT FROM 'done', COALESCE(NEW.story_points, 0));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_work_tasks_sprint_log AFTER INSERT OR UPDATE ON work_tasks
    FOR EACH ROW EXECUTE FUNCTION work_sprint_log_task();
