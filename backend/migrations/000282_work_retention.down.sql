-- Destroyed content does not come back; the reports are lost.
DROP INDEX IF EXISTS idx_work_tasks_unpurged;
ALTER TABLE work_tasks DROP CONSTRAINT IF EXISTS chk_work_tasks_purged;
ALTER TABLE work_tasks DROP COLUMN IF EXISTS purged_at;
DROP TRIGGER IF EXISTS trg_organization_members_work_departure ON organization_members;
DROP FUNCTION IF EXISTS track_work_departure();
DROP TABLE IF EXISTS work_departures;
DROP TABLE IF EXISTS work_destruction_reports;
DROP TABLE IF EXISTS work_retention_policies;
