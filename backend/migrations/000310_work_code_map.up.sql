-- CF-292: a code repository linked to a work management project and the map
-- of its modules, and the module of a task or a request. Off by default: the
-- organization turns it on in work_code_settings; while it is off nothing here
-- is read or written and every route answers 404.

CREATE TABLE work_code_settings (
    organization_id BIGINT      PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    enabled         BOOLEAN     NOT NULL DEFAULT false,
    updated_by      BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One repository per project. It is read through the platform's GitHub App,
-- installed by the customer on the repository; no token is stored here.
CREATE TABLE work_code_repositories (
    id               BIGSERIAL   PRIMARY KEY,
    uuid             UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id  BIGINT      NOT NULL,
    project_id       BIGINT      NOT NULL,
    provider         TEXT        NOT NULL CHECK (provider IN ('github')),
    repository       TEXT        NOT NULL CHECK (length(repository) BETWEEN 3 AND 200),
    -- Empty: the repository's default branch.
    branch           TEXT        NOT NULL DEFAULT '' CHECK (length(branch) <= 250),
    extracted_at     TIMESTAMPTZ NULL,
    extracted_commit TEXT        NOT NULL DEFAULT '',
    created_by       BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_code_repositories_project UNIQUE (organization_id, project_id),
    CONSTRAINT fk_work_code_repositories_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE TRIGGER trg_work_code_repositories_updated BEFORE UPDATE ON work_code_repositories
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- A module of the project's software. An extracted module carries the key it
-- was found under (its folder); extracting again updates it unless a person
-- edited it, and removes it when the folder is gone and nobody edited it.
-- A manual module has no key and is never touched by an extraction.
CREATE TABLE work_code_modules (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    name            TEXT        NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    description     TEXT        NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    paths           TEXT[]      NOT NULL DEFAULT '{}' CHECK (cardinality(paths) <= 50),
    owners          TEXT[]      NOT NULL DEFAULT '{}' CHECK (cardinality(owners) <= 20),
    source          TEXT        NOT NULL CHECK (source IN ('extracted', 'manual')),
    extract_key     TEXT        NULL CHECK (extract_key IS NULL OR source = 'extracted'),
    edited          BOOLEAN     NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_code_modules_org_id UNIQUE (organization_id, id),
    CONSTRAINT fk_work_code_modules_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_work_code_modules_name ON work_code_modules (organization_id, project_id, lower(name));
CREATE UNIQUE INDEX uq_work_code_modules_key ON work_code_modules (organization_id, project_id, extract_key)
    WHERE extract_key IS NOT NULL;
CREATE TRIGGER trg_work_code_modules_updated BEFORE UPDATE ON work_code_modules
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- The module of a task. It counts only while the module is of the task's
-- project: a task moved to another project reads as having none.
CREATE TABLE work_task_code_modules (
    organization_id BIGINT      NOT NULL,
    task_id         BIGINT      NOT NULL,
    module_id       BIGINT      NOT NULL,
    set_by          BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    set_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, task_id),
    CONSTRAINT fk_work_task_code_modules_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_task_code_modules_module FOREIGN KEY (organization_id, module_id)
        REFERENCES work_code_modules (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_task_code_modules_module ON work_task_code_modules (organization_id, module_id);

-- The module of a request (a conversation linked to a project), same rule.
CREATE TABLE work_request_code_modules (
    organization_id BIGINT      NOT NULL,
    conversation_id BIGINT      NOT NULL,
    module_id       BIGINT      NOT NULL,
    set_by          BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    set_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, conversation_id),
    CONSTRAINT fk_work_request_code_modules_request FOREIGN KEY (conversation_id)
        REFERENCES work_requests (conversation_id) ON DELETE CASCADE,
    CONSTRAINT fk_work_request_code_modules_conversation FOREIGN KEY (organization_id, conversation_id)
        REFERENCES conversations (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_request_code_modules_module FOREIGN KEY (organization_id, module_id)
        REFERENCES work_code_modules (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_request_code_modules_module ON work_request_code_modules (organization_id, module_id);
