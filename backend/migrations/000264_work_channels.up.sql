-- Work management chat channels for departments, teams/sub-teams, and projects (TMS-39).

-- 1. Allow kind = 'channel' on internal_threads.
ALTER TABLE internal_threads DROP CONSTRAINT IF EXISTS internal_threads_kind_check;
ALTER TABLE internal_threads
    ADD CONSTRAINT internal_threads_kind_check CHECK (kind IN ('direct', 'group', 'swarm', 'channel'));

-- 2. Add edit/soft-delete timestamps to internal_messages and allow empty body only when soft-deleted.
ALTER TABLE internal_messages
    ADD COLUMN IF NOT EXISTS edited_at  TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ NULL;

ALTER TABLE internal_messages DROP CONSTRAINT IF EXISTS internal_messages_body_check;
ALTER TABLE internal_messages
    ADD CONSTRAINT internal_messages_body_check
    CHECK ((deleted_at IS NOT NULL AND body = '') OR (deleted_at IS NULL AND length(trim(body)) BETWEEN 1 AND 8000));

CREATE INDEX IF NOT EXISTS idx_internal_messages_thread_active
    ON internal_messages (organization_id, thread_id, id DESC)
    WHERE deleted_at IS NULL;

-- 3. Link channel threads to exactly one of department, team, or project.
CREATE TABLE work_channels (
    id              BIGSERIAL PRIMARY KEY,
    organization_id BIGINT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    thread_id       BIGINT NOT NULL,
    department_id   BIGINT NULL,
    team_id         BIGINT NULL,
    project_id      BIGINT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT uq_work_channels_thread UNIQUE (organization_id, thread_id),
    CONSTRAINT chk_work_channels_scope CHECK (num_nonnulls(department_id, team_id, project_id) = 1),
    CONSTRAINT fk_work_channels_thread
        FOREIGN KEY (organization_id, thread_id) REFERENCES internal_threads(organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_channels_department
        FOREIGN KEY (organization_id, department_id) REFERENCES departments(organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_channels_team
        FOREIGN KEY (organization_id, team_id) REFERENCES teams(organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_channels_project
        FOREIGN KEY (organization_id, project_id) REFERENCES work_projects(organization_id, id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX uq_work_channels_department
    ON work_channels (organization_id, department_id)
    WHERE department_id IS NOT NULL;

CREATE UNIQUE INDEX uq_work_channels_team
    ON work_channels (organization_id, team_id)
    WHERE team_id IS NOT NULL;

CREATE UNIQUE INDEX uq_work_channels_project
    ON work_channels (organization_id, project_id)
    WHERE project_id IS NOT NULL;

CREATE TRIGGER trg_work_channels_updated_at
    BEFORE UPDATE ON work_channels
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 4. Per-user read markers for work channels (derived membership, never internal_thread_members).
CREATE TABLE work_channel_reads (
    organization_id BIGINT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    thread_id       BIGINT NOT NULL,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    last_read_at    TIMESTAMPTZ NOT NULL DEFAULT now(),

    PRIMARY KEY (organization_id, thread_id, user_id),
    CONSTRAINT fk_work_channel_reads_thread
        FOREIGN KEY (organization_id, thread_id) REFERENCES internal_threads(organization_id, id) ON DELETE CASCADE
);
