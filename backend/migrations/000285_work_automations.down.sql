DELETE FROM automation_rules WHERE trigger_event LIKE 'work.%';
ALTER TABLE automation_executions
    DROP COLUMN work_task_id,
    ALTER COLUMN conversation_uuid SET NOT NULL;
ALTER TABLE automation_rules
    DROP CONSTRAINT chk_automation_rules_work_scope,
    DROP COLUMN work_department_id,
    DROP COLUMN work_project_id;
