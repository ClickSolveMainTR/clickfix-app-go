-- TMS-38: notes and wiki pages. A page belongs to one member (a note), to a
-- department or to a project, and stands in a tree with the others there.
CREATE TABLE work_pages (
    id              BIGSERIAL    PRIMARY KEY,
    uuid            UUID         NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    owner_user_id   BIGINT       NULL,
    department_id   BIGINT       NULL,
    project_id      BIGINT       NULL,
    parent_id       BIGINT       NULL,
    title           VARCHAR(200) NOT NULL,
    body            TEXT         NOT NULL DEFAULT '',
    -- The number of the newest row in work_page_versions.
    version         BIGINT       NOT NULL DEFAULT 1,
    created_by      BIGINT       NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ  NULL,
    -- The page somebody deleted; the pages below went and come back with it.
    deleted_with    BIGINT       NULL,
    CONSTRAINT uq_work_pages_organization_id UNIQUE (organization_id, id),
    CONSTRAINT chk_work_pages_title CHECK (length(btrim(title)) > 0),
    CONSTRAINT chk_work_pages_body CHECK (char_length(body) <= 100000),
    CONSTRAINT chk_work_pages_space CHECK (num_nonnulls(owner_user_id, department_id, project_id) = 1),
    CONSTRAINT chk_work_pages_deleted CHECK ((deleted_at IS NULL) = (deleted_with IS NULL)),
    -- Notes go with their owner.
    CONSTRAINT fk_work_pages_owner FOREIGN KEY (organization_id, owner_user_id)
        REFERENCES organization_members (organization_id, user_id) ON DELETE CASCADE,
    -- A department that still has a wiki is not deleted (409 DEPARTMENT_IN_USE).
    CONSTRAINT fk_work_pages_department FOREIGN KEY (organization_id, department_id)
        REFERENCES departments (organization_id, id),
    CONSTRAINT fk_work_pages_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_pages_parent FOREIGN KEY (organization_id, parent_id)
        REFERENCES work_pages (organization_id, id) ON DELETE SET NULL (parent_id),
    CONSTRAINT fk_work_pages_deleted_with FOREIGN KEY (organization_id, deleted_with)
        REFERENCES work_pages (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_pages_owner ON work_pages (organization_id, owner_user_id) WHERE owner_user_id IS NOT NULL;
CREATE INDEX idx_work_pages_department ON work_pages (organization_id, department_id) WHERE department_id IS NOT NULL;
CREATE INDEX idx_work_pages_project ON work_pages (organization_id, project_id) WHERE project_id IS NOT NULL;
CREATE INDEX idx_work_pages_parent ON work_pages (organization_id, parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX idx_work_pages_deleted_with ON work_pages (organization_id, deleted_with) WHERE deleted_with IS NOT NULL;

-- Every saved text, the current one too.
CREATE TABLE work_page_versions (
    id              BIGSERIAL    PRIMARY KEY,
    organization_id BIGINT       NOT NULL,
    page_id         BIGINT       NOT NULL,
    version         BIGINT       NOT NULL,
    title           VARCHAR(200) NOT NULL,
    body            TEXT         NOT NULL,
    -- The version this one brought back.
    restored_from   BIGINT       NULL,
    saved_by        BIGINT       NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_page_versions UNIQUE (organization_id, page_id, version),
    CONSTRAINT fk_work_page_versions_page FOREIGN KEY (organization_id, page_id)
        REFERENCES work_pages (organization_id, id) ON DELETE CASCADE
);

-- The text several people write together, as in work_task_drafts (TMS-37).
CREATE TABLE work_page_drafts (
    organization_id BIGINT      NOT NULL,
    page_id         BIGINT      NOT NULL,
    state           BYTEA       NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, page_id),
    CONSTRAINT fk_work_page_drafts_page FOREIGN KEY (organization_id, page_id)
        REFERENCES work_pages (organization_id, id) ON DELETE CASCADE
);
