-- Goals (TMS-34): a tree per organization. A goal belongs to the organization,
-- to a department or to a project. Progress is counted from what is linked, so
-- nothing about it is stored.
CREATE TABLE work_goals (
    id              BIGSERIAL     PRIMARY KEY,
    uuid            UUID          NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    parent_id       BIGINT        NULL,
    department_id   BIGINT        NULL,
    project_id      BIGINT        NULL,
    name            VARCHAR(120)  NOT NULL,
    description     VARCHAR(1000) NOT NULL DEFAULT '',
    due_date        DATE          NULL,
    created_by      BIGINT        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_goals_organization_id UNIQUE (organization_id, id),
    CONSTRAINT chk_work_goals_name CHECK (length(btrim(name)) > 0),
    CONSTRAINT chk_work_goals_scope CHECK (department_id IS NULL OR project_id IS NULL),
    CONSTRAINT fk_work_goals_parent FOREIGN KEY (organization_id, parent_id)
        REFERENCES work_goals (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_goals_department FOREIGN KEY (organization_id, department_id)
        REFERENCES departments (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_goals_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_goals_organization ON work_goals (organization_id, parent_id);
CREATE TRIGGER trg_work_goals_updated BEFORE UPDATE ON work_goals
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE work_goal_tasks (
    organization_id BIGINT NOT NULL,
    goal_id         BIGINT NOT NULL,
    task_id         BIGINT NOT NULL,
    PRIMARY KEY (goal_id, task_id),
    CONSTRAINT fk_work_goal_tasks_goal FOREIGN KEY (organization_id, goal_id)
        REFERENCES work_goals (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_goal_tasks_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE
);

CREATE TABLE work_goal_milestones (
    organization_id BIGINT NOT NULL,
    goal_id         BIGINT NOT NULL,
    milestone_id    BIGINT NOT NULL,
    PRIMARY KEY (goal_id, milestone_id),
    CONSTRAINT fk_work_goal_milestones_goal FOREIGN KEY (organization_id, goal_id)
        REFERENCES work_goals (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_goal_milestones_milestone FOREIGN KEY (milestone_id)
        REFERENCES work_milestones (id) ON DELETE CASCADE
);
