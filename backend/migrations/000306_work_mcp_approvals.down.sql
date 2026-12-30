-- Data-loss note: the MCP approvals are lost. Audit rows written by MCP stay
-- (the log is append-only), so the old client list is restored NOT VALID:
-- it applies to new rows only.
ALTER TABLE work_audit_events DROP CONSTRAINT work_audit_events_client_check;
ALTER TABLE work_audit_events ADD CONSTRAINT work_audit_events_client_check
    CHECK (client IN ('web', 'mobile', 'worker')) NOT VALID;
DROP TABLE IF EXISTS work_mcp_approvals;
