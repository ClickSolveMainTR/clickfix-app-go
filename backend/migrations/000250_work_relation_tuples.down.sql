-- Data-loss note: drops every access tuple of the work management module.
DROP TRIGGER IF EXISTS trg_departments_drop_work_tuples ON departments;
DROP TRIGGER IF EXISTS trg_teams_drop_work_tuples ON teams;
DROP TRIGGER IF EXISTS trg_organization_members_drop_work_tuples ON organization_members;
DROP TRIGGER IF EXISTS trg_department_members_authz_version ON department_members;
DROP TRIGGER IF EXISTS trg_team_members_authz_version ON team_members;
DROP TRIGGER IF EXISTS trg_teams_authz_version ON teams;
DROP TABLE IF EXISTS work_relation_tuples;
DROP TABLE IF EXISTS work_authz_versions;
DROP FUNCTION IF EXISTS drop_work_object_tuples();
DROP FUNCTION IF EXISTS drop_work_member_tuples();
DROP FUNCTION IF EXISTS bump_work_authz_version();
