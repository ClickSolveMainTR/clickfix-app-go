-- TMS-23: dependencies between tasks of one project. The blocked task waits
-- for the blocker. The use case refuses circles while it holds the project.
CREATE TABLE work_task_dependencies (
    organization_id BIGINT NOT NULL,
    project_id      BIGINT NOT NULL,
    blocked_id      BIGINT NOT NULL,
    blocker_id      BIGINT NOT NULL,
    PRIMARY KEY (organization_id, project_id, blocked_id, blocker_id),
    CONSTRAINT chk_work_task_dependencies_self CHECK (blocked_id <> blocker_id),
    CONSTRAINT fk_work_task_dependencies_blocked FOREIGN KEY (organization_id, project_id, blocked_id)
        REFERENCES work_tasks (organization_id, project_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_task_dependencies_blocker FOREIGN KEY (organization_id, project_id, blocker_id)
        REFERENCES work_tasks (organization_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_task_dependencies_blocker ON work_task_dependencies (organization_id, project_id, blocker_id);
