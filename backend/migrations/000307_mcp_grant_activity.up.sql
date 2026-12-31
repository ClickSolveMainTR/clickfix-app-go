-- TMS-71: the action history of a connected agent is read by connection
-- (grant uuid) from the work audit log and the activity log.
CREATE INDEX IF NOT EXISTS idx_work_audit_events_mcp_grant
    ON work_audit_events (organization_id, resource_uuid, created_at DESC)
    WHERE action = 'work.mcp.tool_called';

CREATE INDEX IF NOT EXISTS idx_activity_events_mcp_grant
    ON activity_events (organization_id, resource_uuid, created_at DESC)
    WHERE action = 'mcp.tool_called';
