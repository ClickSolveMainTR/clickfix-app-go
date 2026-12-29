-- Data-loss note: custom roles and everything given with them are deleted.
DELETE FROM work_relation_tuples WHERE role_id IS NOT NULL;
-- The deferred version triggers must run before the table can be altered.
SET CONSTRAINTS ALL IMMEDIATE;
DROP INDEX idx_work_relation_tuples_role;
ALTER TABLE work_relation_tuples
    DROP CONSTRAINT uq_work_relation_tuples,
    ADD CONSTRAINT uq_work_relation_tuples UNIQUE
        (organization_id, object_type, object_id, relation, subject_type, subject_id, subject_relation),
    DROP CONSTRAINT chk_work_relation_tuples_role,
    DROP CONSTRAINT fk_work_relation_tuples_role,
    DROP COLUMN role_id;
DROP TABLE work_roles;
