-- Data-loss note: the archived jobs, the per-organization flag and the grants
-- of the permission are dropped.
DELETE FROM role_permissions WHERE permission_id IN (SELECT id FROM permissions WHERE slug = 'tenant.conversations.hand_to_ai');
DELETE FROM permissions WHERE slug = 'tenant.conversations.hand_to_ai';
DROP TABLE ai_agent_job_archive;
ALTER TABLE ai_agent_configs DROP COLUMN owner_rule;
