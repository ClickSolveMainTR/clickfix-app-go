-- The requests and their reasons are lost, and so are the grants of
-- tenant.work.chat_review; the audit log keeps who read what.
DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE slug = 'tenant.work.chat_review');
DELETE FROM permissions WHERE slug = 'tenant.work.chat_review';
DROP TABLE IF EXISTS work_chat_reviews;
