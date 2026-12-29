-- TMS-51: the tasks of a request. A request can have several tasks and a task
-- several requests. The link belongs to the request: it goes when the
-- conversation leaves its project, and stays when it moves to another one.
ALTER TABLE work_requests ADD CONSTRAINT uq_work_requests_organization UNIQUE (organization_id, conversation_id);
CREATE TABLE work_request_tasks (
    organization_id BIGINT      NOT NULL,
    conversation_id BIGINT      NOT NULL,
    task_id         BIGINT      NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, conversation_id, task_id),
    CONSTRAINT fk_work_request_tasks_request FOREIGN KEY (organization_id, conversation_id)
        REFERENCES work_requests (organization_id, conversation_id) ON DELETE CASCADE,
    CONSTRAINT fk_work_request_tasks_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_request_tasks_task ON work_request_tasks (organization_id, task_id);

-- In which project a task is opened from a request of project_id: one row per
-- category of the request or department of the conversation. It is what the
-- form starts with; without a row that is the project of the request.
CREATE TABLE work_request_targets (
    id                BIGSERIAL PRIMARY KEY,
    organization_id   BIGINT    NOT NULL,
    project_id        BIGINT    NOT NULL,
    category_id       BIGINT    NULL,
    -- Constant: with it in the key below only a request category fits.
    category_kind     TEXT      NOT NULL DEFAULT 'request_category',
    department_id     BIGINT    NULL,
    target_project_id BIGINT    NOT NULL,
    CONSTRAINT chk_work_request_targets_kind CHECK (category_kind = 'request_category'),
    CONSTRAINT chk_work_request_targets_one CHECK (num_nonnulls(category_id, department_id) = 1),
    CONSTRAINT uq_work_request_targets_category UNIQUE (organization_id, project_id, category_id),
    CONSTRAINT uq_work_request_targets_department UNIQUE (organization_id, project_id, department_id),
    CONSTRAINT fk_work_request_targets_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_request_targets_target FOREIGN KEY (organization_id, target_project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_request_targets_category FOREIGN KEY (organization_id, category_kind, category_id)
        REFERENCES work_config_items (organization_id, kind, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_request_targets_department FOREIGN KEY (organization_id, department_id)
        REFERENCES departments (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_request_targets_target ON work_request_targets (organization_id, target_project_id);
CREATE INDEX idx_work_request_targets_category ON work_request_targets (organization_id, category_id) WHERE category_id IS NOT NULL;
CREATE INDEX idx_work_request_targets_department ON work_request_targets (organization_id, department_id) WHERE department_id IS NOT NULL;
