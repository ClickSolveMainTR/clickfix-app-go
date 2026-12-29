-- TMS-37: the text several people write together, before somebody saves it to
-- the task. state is a Yjs document and only the collab service reads it.
CREATE TABLE work_task_drafts (
    organization_id BIGINT NOT NULL,
    task_id         BIGINT NOT NULL,
    state           BYTEA NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, task_id),
    CONSTRAINT fk_work_task_drafts_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE
);
