-- Data-loss note: drops direct department memberships and the team hierarchy
-- (every team is a top-level team again).
DROP TABLE IF EXISTS department_members;
DROP INDEX IF EXISTS idx_teams_parent;
ALTER TABLE teams DROP CONSTRAINT IF EXISTS chk_teams_parent;
ALTER TABLE teams DROP CONSTRAINT IF EXISTS fk_teams_parent;
ALTER TABLE teams DROP COLUMN IF EXISTS parent_id;
