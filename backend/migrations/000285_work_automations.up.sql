-- Automation rules of work management (TMS-28) are rules of the existing
-- engine that belong to a project or a department and act on tasks.
ALTER TABLE automation_rules
    ADD COLUMN work_department_id BIGINT NULL,
    ADD COLUMN work_project_id    BIGINT NULL,
    ADD CONSTRAINT fk_automation_rules_work_department FOREIGN KEY (organization_id, work_department_id)
        REFERENCES departments (organization_id, id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_automation_rules_work_project FOREIGN KEY (organization_id, work_project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    -- Only and all work.* triggers have a scope, and exactly one.
    ADD CONSTRAINT chk_automation_rules_work_scope
        CHECK (num_nonnulls(work_department_id, work_project_id) = CASE WHEN trigger_event LIKE 'work.%' THEN 1 ELSE 0 END);
CREATE INDEX idx_automation_rules_work_department ON automation_rules (organization_id, work_department_id) WHERE work_department_id IS NOT NULL;
CREATE INDEX idx_automation_rules_work_project ON automation_rules (organization_id, work_project_id) WHERE work_project_id IS NOT NULL;

-- An execution is about a conversation or a task.
ALTER TABLE automation_executions
    ALTER COLUMN conversation_uuid DROP NOT NULL,
    ADD COLUMN work_task_id BIGINT NULL,
    ADD CONSTRAINT fk_automation_executions_work_task FOREIGN KEY (organization_id, work_task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE,
    ADD CONSTRAINT chk_automation_executions_subject CHECK (num_nonnulls(conversation_uuid, work_task_id) = 1),
    ADD CONSTRAINT uq_automation_executions_work_task UNIQUE (organization_id, rule_id, event_id, work_task_id);
CREATE INDEX idx_automation_executions_work_task ON automation_executions (organization_id, work_task_id) WHERE work_task_id IS NOT NULL;
