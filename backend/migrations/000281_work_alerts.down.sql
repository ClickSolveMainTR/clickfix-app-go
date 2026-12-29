-- Data-loss note: drops the alarms and the changed rules.
DROP INDEX IF EXISTS idx_work_audit_events_created;
DROP TABLE IF EXISTS work_alert_cursors;
DROP TABLE IF EXISTS work_alerts;
DROP TABLE IF EXISTS work_alert_rules;
