-- TMS-20: projects of the work management module.
--
-- A project belongs to one owner department and may have contributing
-- departments, members and environments. Its key is the prefix of the task
-- codes (MOB-123) and stays reserved after archiving.
--
-- work_project_members is the record of truth for project membership; the
-- permission tuples of TMS-7 are written from it in the same transaction.

CREATE TABLE work_projects (
    id                  BIGSERIAL    PRIMARY KEY,
    uuid                UUID         NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id     BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    owner_department_id BIGINT       NOT NULL,
    key                 VARCHAR(10)  NOT NULL,
    name                VARCHAR(120) NOT NULL,
    description         TEXT         NOT NULL DEFAULT '',
    -- Access rules: work_private_projects (000252), kept by the trigger below.
    privacy             TEXT         NOT NULL DEFAULT 'internal',
    version             BIGINT       NOT NULL DEFAULT 1,
    created_by          BIGINT       NULL REFERENCES users (id) ON DELETE SET NULL,
    archived_at         TIMESTAMPTZ  NULL,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_projects_org_id UNIQUE (organization_id, id),
    CONSTRAINT uq_work_projects_org_key UNIQUE (organization_id, key),
    CONSTRAINT chk_work_projects_key CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$'),
    CONSTRAINT chk_work_projects_name CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    CONSTRAINT chk_work_projects_privacy CHECK (privacy IN ('internal', 'restricted', 'private')),
    -- A department that owns a project cannot be deleted; move the project first.
    CONSTRAINT fk_work_projects_owner FOREIGN KEY (organization_id, owner_department_id)
        REFERENCES departments (organization_id, id)
);
CREATE INDEX idx_work_projects_owner ON work_projects (organization_id, owner_department_id);
CREATE TRIGGER trg_work_projects_updated BEFORE UPDATE ON work_projects
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_work_projects_privacy AFTER INSERT OR DELETE OR UPDATE OF privacy ON work_projects
    FOR EACH ROW EXECUTE FUNCTION sync_work_project_privacy();

CREATE TABLE work_project_departments (
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    department_id   BIGINT      NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, project_id, department_id),
    FOREIGN KEY (organization_id, project_id) REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, department_id) REFERENCES departments (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_project_departments_department ON work_project_departments (organization_id, department_id);

CREATE TABLE work_project_members (
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    user_id         BIGINT      NOT NULL,
    role            TEXT        NOT NULL DEFAULT 'viewer' CHECK (role IN ('viewer', 'editor', 'manager')),
    added_by        BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, project_id, user_id),
    FOREIGN KEY (organization_id, project_id) REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, user_id) REFERENCES organization_members (organization_id, user_id) ON DELETE CASCADE
);
CREATE INDEX idx_work_project_members_user ON work_project_members (organization_id, user_id);

CREATE TABLE work_project_environments (
    id              BIGSERIAL    PRIMARY KEY,
    uuid            UUID         NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT       NOT NULL,
    project_id      BIGINT       NOT NULL,
    kind            TEXT         NOT NULL CHECK (kind IN ('prod', 'stage', 'dev')),
    name            VARCHAR(80)  NOT NULL CHECK (length(btrim(name)) > 0),
    url             TEXT         NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    UNIQUE (organization_id, id),
    FOREIGN KEY (organization_id, project_id) REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_work_project_environments_name
    ON work_project_environments (organization_id, project_id, lower(name));
CREATE TRIGGER trg_work_project_environments_updated BEFORE UPDATE ON work_project_environments
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
