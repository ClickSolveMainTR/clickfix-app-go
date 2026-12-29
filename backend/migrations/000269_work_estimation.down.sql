DROP TABLE IF EXISTS work_department_settings;
ALTER TABLE work_tasks DROP COLUMN IF EXISTS story_points;
ALTER TABLE work_projects DROP COLUMN IF EXISTS estimation_measure;
