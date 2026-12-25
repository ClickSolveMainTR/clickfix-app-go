-- TMS-29: the activity of one task is read from the audit log.
CREATE INDEX work_audit_events_task_idx ON work_audit_events (organization_id, resource_uuid, seq DESC)
    WHERE resource = 'work.tasks';
