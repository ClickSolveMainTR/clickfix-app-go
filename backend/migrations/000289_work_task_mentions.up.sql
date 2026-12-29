-- TMS-36: people the description of a task mentions. The text shows only the
-- name; these rows say who was told.
CREATE TABLE work_task_mentions (
    organization_id BIGINT NOT NULL,
    task_id         BIGINT NOT NULL,
    user_id         BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (organization_id, task_id, user_id),
    CONSTRAINT fk_work_task_mentions_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_task_mentions_user ON work_task_mentions (user_id);
