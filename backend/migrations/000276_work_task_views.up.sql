-- TMS-26: saved views of the task list of a project. Without an owner the view
-- is shared: everybody who sees the project sees it.
CREATE TABLE work_task_views (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    owner_user_id   BIGINT      NULL,
    name            TEXT        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    filters         JSONB       NOT NULL CHECK (jsonb_typeof(filters) = 'object'),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_work_task_views_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    -- Personal views go with their owner.
    CONSTRAINT fk_work_task_views_owner FOREIGN KEY (organization_id, owner_user_id)
        REFERENCES organization_members (organization_id, user_id) ON DELETE CASCADE
);
CREATE INDEX idx_work_task_views_project ON work_task_views (organization_id, project_id);
CREATE INDEX idx_work_task_views_owner ON work_task_views (organization_id, owner_user_id) WHERE owner_user_id IS NOT NULL;
CREATE TRIGGER trg_work_task_views_updated BEFORE UPDATE ON work_task_views
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
