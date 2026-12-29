-- Data-loss note: drops every status, label and priority set of the work module.
DROP TRIGGER IF EXISTS trg_organizations_work_config ON organizations;
DROP FUNCTION IF EXISTS organizations_work_config();
DROP FUNCTION IF EXISTS work_seed_config(BIGINT);
DROP TABLE IF EXISTS work_config_items;
DROP TABLE IF EXISTS work_config_sets;
