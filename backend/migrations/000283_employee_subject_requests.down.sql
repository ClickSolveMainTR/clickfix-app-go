-- Data-loss note: the requests of employees are deleted. Their export files
-- stay in the storage; purge them before going down.
DELETE FROM data_subject_requests WHERE user_id IS NOT NULL;
DROP INDEX idx_data_subject_requests_user;
ALTER TABLE data_subject_requests DROP CONSTRAINT data_subject_requests_status_check;
ALTER TABLE data_subject_requests ADD CONSTRAINT data_subject_requests_status_check
    CHECK (status IN ('pending', 'processing', 'completed'));
ALTER TABLE data_subject_requests DROP CONSTRAINT chk_data_subject_requests_subject;
ALTER TABLE data_subject_requests DROP COLUMN received_on;
ALTER TABLE data_subject_requests DROP COLUMN user_id;
ALTER TABLE data_subject_requests ALTER COLUMN contact_id SET NOT NULL;
