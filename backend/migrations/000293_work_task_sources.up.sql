-- TMS-43: the chat message a task was opened from. The task keeps its own
-- description; this is only the way back to the conversation.
CREATE TABLE work_task_sources (
    organization_id BIGINT NOT NULL,
    task_id         BIGINT NOT NULL,
    message_id      BIGINT NOT NULL,
    PRIMARY KEY (organization_id, task_id),
    CONSTRAINT fk_work_task_sources_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_task_sources_message FOREIGN KEY (organization_id, message_id)
        REFERENCES internal_messages (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_task_sources_message ON work_task_sources (organization_id, message_id);
