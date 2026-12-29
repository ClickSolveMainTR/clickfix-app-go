-- TMS-9: custom roles of a department. A custom role is a named list of
-- permissions that is given on its department or a team in it.
CREATE TABLE work_roles (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid(),
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    department_id   BIGINT      NOT NULL,
    name            TEXT        NOT NULL,
    description     TEXT        NOT NULL DEFAULT '',
    -- Names from internal/modules/work/authz/permissions.go.
    permissions     TEXT[]      NOT NULL,
    version         BIGINT      NOT NULL DEFAULT 1,
    created_by      BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_roles_uuid UNIQUE (uuid),
    CONSTRAINT uq_work_roles_org_id UNIQUE (organization_id, id),
    CONSTRAINT fk_work_roles_department FOREIGN KEY (organization_id, department_id)
        REFERENCES departments (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT chk_work_roles_name CHECK (char_length(name) BETWEEN 1 AND 100),
    CONSTRAINT chk_work_roles_permissions CHECK (
        'view' = ANY (permissions) AND permissions <@ ARRAY[
            'view', 'edit', 'create_projects', 'edit_project_settings', 'manage_members', 'manage_roles'])
);
CREATE UNIQUE INDEX uq_work_roles_name ON work_roles (department_id, lower(name));
CREATE TRIGGER trg_work_roles_set_updated_at
    BEFORE UPDATE ON work_roles FOR EACH ROW EXECUTE FUNCTION set_updated_at();
-- A changed role changes what its holders can reach. Deleting one also deletes
-- its tuples, which bump the version themselves.
CREATE CONSTRAINT TRIGGER trg_work_roles_authz_version
    AFTER UPDATE OF permissions ON work_roles
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();

-- A given custom role is a tuple with relation 'custom'. It stays in this table
-- so that privacy, temporary access and the clean-up triggers apply to it too.
ALTER TABLE work_relation_tuples
    ADD COLUMN role_id BIGINT NULL,
    ADD CONSTRAINT fk_work_relation_tuples_role FOREIGN KEY (organization_id, role_id)
        REFERENCES work_roles (organization_id, id) ON DELETE CASCADE,
    ADD CONSTRAINT chk_work_relation_tuples_role CHECK (
        (relation = 'custom') = (role_id IS NOT NULL)
        AND (role_id IS NULL OR object_type IN ('department', 'team'))),
    DROP CONSTRAINT uq_work_relation_tuples,
    ADD CONSTRAINT uq_work_relation_tuples UNIQUE NULLS NOT DISTINCT
        (organization_id, object_type, object_id, relation, subject_type, subject_id, subject_relation, role_id);
CREATE INDEX idx_work_relation_tuples_role ON work_relation_tuples (organization_id, role_id)
    WHERE role_id IS NOT NULL;
