DROP TRIGGER trg_work_tasks_sprint_log ON work_tasks;
DROP FUNCTION work_sprint_log_task();
DROP TABLE work_sprint_log;
ALTER TABLE work_tasks DROP COLUMN sprint_id;
DROP TABLE work_sprints;
