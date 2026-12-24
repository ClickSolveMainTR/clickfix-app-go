-- Data-loss note: the whole work management audit log is lost and cannot be
-- rebuilt.
DROP FUNCTION IF EXISTS work_audit_broken_seq(bigint);
DROP FUNCTION IF EXISTS work_audit_hash(work_audit_events);
DROP TABLE IF EXISTS work_audit_events;
DROP TABLE IF EXISTS work_audit_heads;
DROP FUNCTION IF EXISTS work_audit_chain();
DROP FUNCTION IF EXISTS work_audit_guard();
