DELETE FROM notification_templates WHERE code = 'work.portal_login_code';
DROP TRIGGER IF EXISTS trg_contacts_portal_account ON contacts;
DROP FUNCTION IF EXISTS delete_work_portal_account();
DROP TABLE IF EXISTS work_portal_sessions;
DROP TABLE IF EXISTS work_portal_codes;
DROP TABLE IF EXISTS work_portal_accounts;
