DROP TABLE work_monitor_events;
ALTER TABLE work_environment_monitors DROP COLUMN last_up, DROP COLUMN last_checked_at;
DROP TABLE work_uptime_webhooks;
