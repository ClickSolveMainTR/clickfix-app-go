DROP TABLE work_request_targets;
DROP TABLE work_request_tasks;
ALTER TABLE work_requests DROP CONSTRAINT uq_work_requests_organization;
