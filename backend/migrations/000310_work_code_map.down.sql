-- Data-loss note: drops the linked repositories, module maps and the modules
-- of tasks and requests (CF-292).
DROP TABLE IF EXISTS work_request_code_modules;
DROP TABLE IF EXISTS work_task_code_modules;
DROP TABLE IF EXISTS work_code_modules;
DROP TABLE IF EXISTS work_code_repositories;
DROP TABLE IF EXISTS work_code_settings;
