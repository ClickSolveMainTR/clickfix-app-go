-- TMS-50: mail to the inbox of a project from somebody the project did not
-- invite, or whose sender is not proven. The conversation is in the inbox and
-- waits here until the team makes it a request of the project or turns it down;
-- both delete the row.
CREATE TABLE work_waiting_requests (
    conversation_id BIGINT      PRIMARY KEY,
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    reason          TEXT        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_work_waiting_requests_reason CHECK (reason IN ('uninvited', 'unverified')),
    CONSTRAINT fk_work_waiting_requests_conversation FOREIGN KEY (organization_id, conversation_id)
        REFERENCES conversations (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_waiting_requests_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_waiting_requests_project ON work_waiting_requests (organization_id, project_id);
