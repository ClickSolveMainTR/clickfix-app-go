-- TMS-84: data subject requests of employees next to those of customers. The
-- subject is either a contact or a user.
ALTER TABLE data_subject_requests ALTER COLUMN contact_id DROP NOT NULL;
ALTER TABLE data_subject_requests ADD COLUMN user_id BIGINT NULL REFERENCES users (id) ON DELETE CASCADE;
-- The day the person asked: the time to answer runs from it.
ALTER TABLE data_subject_requests ADD COLUMN received_on DATE NULL;
ALTER TABLE data_subject_requests ADD CONSTRAINT chk_data_subject_requests_subject
    CHECK ((contact_id IS NULL) <> (user_id IS NULL) AND (user_id IS NULL OR received_on IS NOT NULL));
-- cancelled: the person was a member again before the erasure ran.
ALTER TABLE data_subject_requests DROP CONSTRAINT data_subject_requests_status_check;
ALTER TABLE data_subject_requests ADD CONSTRAINT data_subject_requests_status_check
    CHECK (status IN ('pending', 'processing', 'completed', 'cancelled'));
CREATE INDEX idx_data_subject_requests_user ON data_subject_requests (organization_id, user_id) WHERE user_id IS NOT NULL;
