-- Data-loss note: drops the AI settings of organizations and projects.
DROP TABLE work_ai_settings;
ALTER TABLE work_projects DROP COLUMN ai_enabled;
