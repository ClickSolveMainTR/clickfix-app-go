-- TMS-48: what becomes of the mail an e-mail inbox receives. New conversations
-- of the inbox are requests of the project, or go to the department. An inbox
-- without a row works as before.
CREATE TABLE work_mailboxes (
    channel_instance_id BIGINT      PRIMARY KEY,
    organization_id     BIGINT      NOT NULL,
    project_id          BIGINT      NULL,
    department_id       BIGINT      NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_work_mailboxes_target CHECK (num_nonnulls(project_id, department_id) = 1),
    CONSTRAINT fk_work_mailboxes_channel FOREIGN KEY (organization_id, channel_instance_id)
        REFERENCES channel_instances (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_mailboxes_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_mailboxes_department FOREIGN KEY (organization_id, department_id)
        REFERENCES departments (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_mailboxes_project ON work_mailboxes (organization_id, project_id) WHERE project_id IS NOT NULL;
CREATE INDEX idx_work_mailboxes_department ON work_mailboxes (organization_id, department_id) WHERE department_id IS NOT NULL;
CREATE TRIGGER trg_work_mailboxes_updated BEFORE UPDATE ON work_mailboxes
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
