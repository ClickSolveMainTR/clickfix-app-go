-- TMS-22: tasks and subtasks of the work management module.
--
-- A task belongs to one project and may be below another task of the same
-- project, to any depth. Its code (MOB-123) is the project key and the number.
-- A deleted task keeps its row, so a number is never given twice.

ALTER TABLE work_projects ADD COLUMN label_required BOOLEAN NOT NULL DEFAULT false;

CREATE TABLE work_tasks (
    id               BIGSERIAL    PRIMARY KEY,
    uuid             UUID         NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id  BIGINT       NOT NULL,
    project_id       BIGINT       NOT NULL,
    number           BIGINT       NOT NULL,
    parent_id        BIGINT       NULL,
    title            VARCHAR(300) NOT NULL,
    description      TEXT         NOT NULL DEFAULT '',
    status_id        BIGINT       NOT NULL,
    priority_id      BIGINT       NOT NULL,
    -- Constant: with them in the keys below a status can only be a status.
    status_kind      TEXT         NOT NULL DEFAULT 'status',
    priority_kind    TEXT         NOT NULL DEFAULT 'priority',
    assignee_user_id BIGINT       NULL,
    start_date       DATE         NULL,
    due_date         DATE         NULL,
    version          BIGINT       NOT NULL DEFAULT 1,
    created_by       BIGINT       NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    deleted_at       TIMESTAMPTZ  NULL,
    CONSTRAINT uq_work_tasks_org_id UNIQUE (organization_id, id),
    CONSTRAINT uq_work_tasks_project_id UNIQUE (organization_id, project_id, id),
    CONSTRAINT uq_work_tasks_number UNIQUE (organization_id, project_id, number),
    CONSTRAINT chk_work_tasks_number CHECK (number > 0),
    CONSTRAINT chk_work_tasks_title CHECK (length(btrim(title)) > 0),
    CONSTRAINT chk_work_tasks_parent CHECK (parent_id <> id),
    CONSTRAINT chk_work_tasks_dates CHECK (start_date <= due_date),
    CONSTRAINT chk_work_tasks_kinds CHECK (status_kind = 'status' AND priority_kind = 'priority'),
    CONSTRAINT fk_work_tasks_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    -- The parent is in the same project.
    CONSTRAINT fk_work_tasks_parent FOREIGN KEY (organization_id, project_id, parent_id)
        REFERENCES work_tasks (organization_id, project_id, id),
    -- An item in use is not deleted: its tasks move first. Checked at commit,
    -- so that deleting the organization or the project may go in any order.
    CONSTRAINT fk_work_tasks_status FOREIGN KEY (organization_id, status_kind, status_id)
        REFERENCES work_config_items (organization_id, kind, id) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT fk_work_tasks_priority FOREIGN KEY (organization_id, priority_kind, priority_id)
        REFERENCES work_config_items (organization_id, kind, id) DEFERRABLE INITIALLY DEFERRED,
    -- Who leaves the organization is no longer the assignee.
    CONSTRAINT fk_work_tasks_assignee FOREIGN KEY (organization_id, assignee_user_id)
        REFERENCES organization_members (organization_id, user_id) ON DELETE SET NULL (assignee_user_id)
);
CREATE INDEX idx_work_tasks_parent ON work_tasks (organization_id, project_id, parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX idx_work_tasks_status ON work_tasks (organization_id, status_id);
CREATE INDEX idx_work_tasks_priority ON work_tasks (organization_id, priority_id);
CREATE INDEX idx_work_tasks_assignee ON work_tasks (organization_id, assignee_user_id) WHERE assignee_user_id IS NOT NULL;
CREATE TRIGGER trg_work_tasks_updated BEFORE UPDATE ON work_tasks
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE work_task_labels (
    organization_id BIGINT NOT NULL,
    task_id         BIGINT NOT NULL,
    label_id        BIGINT NOT NULL,
    label_kind      TEXT   NOT NULL DEFAULT 'label' CHECK (label_kind = 'label'),
    PRIMARY KEY (organization_id, task_id, label_id),
    CONSTRAINT fk_work_task_labels_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_task_labels_label FOREIGN KEY (organization_id, label_kind, label_id)
        REFERENCES work_config_items (organization_id, kind, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_task_labels_label ON work_task_labels (organization_id, label_id);
