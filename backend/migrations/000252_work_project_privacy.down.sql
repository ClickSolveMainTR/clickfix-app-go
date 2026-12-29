-- Data-loss note: private projects become reachable through inherited roles again.
DROP FUNCTION IF EXISTS work_tuple_paused(BIGINT, TEXT, BIGINT, TEXT);
DROP FUNCTION IF EXISTS sync_work_project_privacy();
DROP TABLE IF EXISTS work_private_projects;
