-- Data-loss note: drops every project with its members and environments.
DROP TABLE IF EXISTS work_project_environments;
DROP TABLE IF EXISTS work_project_members;
DROP TABLE IF EXISTS work_project_departments;
DROP TABLE IF EXISTS work_projects;
-- Project ids start again from 1 after a new up; old access must not reach them.
DELETE FROM work_private_projects;
DELETE FROM work_relation_tuples WHERE object_type = 'project';
