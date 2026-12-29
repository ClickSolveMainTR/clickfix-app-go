DROP TABLE IF EXISTS work_task_labels;
DROP TABLE IF EXISTS work_tasks;
ALTER TABLE work_projects DROP COLUMN IF EXISTS label_required;
