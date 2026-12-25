DROP TABLE IF EXISTS work_time_entries;

UPDATE work_projects SET estimation_measure = 'none' WHERE estimation_measure = 'time_tracking';
UPDATE work_department_settings SET estimation_measure = 'none' WHERE estimation_measure = 'time_tracking';
ALTER TABLE work_projects DROP CONSTRAINT work_projects_estimation_measure_check;
ALTER TABLE work_projects ADD CONSTRAINT work_projects_estimation_measure_check
    CHECK (estimation_measure IN ('none', 'story_points'));
ALTER TABLE work_department_settings DROP CONSTRAINT work_department_settings_estimation_measure_check;
ALTER TABLE work_department_settings ADD CONSTRAINT work_department_settings_estimation_measure_check
    CHECK (estimation_measure IN ('none', 'story_points'));
