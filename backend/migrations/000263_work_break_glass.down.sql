-- Data-loss note: ends open break-glass access and removes its history with the
-- reasons, and the tenant.work.break_glass permission with its role grants.
DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE slug = 'tenant.work.break_glass');
DELETE FROM permissions WHERE slug = 'tenant.work.break_glass';

DROP TRIGGER trg_users_end_break_glass ON users;
DROP TRIGGER trg_organization_members_end_break_glass ON organization_members;
DROP TABLE work_break_glass;
DROP FUNCTION end_work_break_glass();
