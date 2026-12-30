-- CF-293: the pre-analysis of requests. A project turns it on (off by
-- default); then AI writes a proposal for each request that comes in: what is
-- asked, the module, files likely touched, acceptance criteria, questions for
-- the customer and an estimate. People edit or reject it.

CREATE TABLE work_pre_analysis_settings (
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    enabled         BOOLEAN     NOT NULL DEFAULT false,
    updated_by      BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, project_id),
    CONSTRAINT fk_work_pre_analysis_settings_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);

-- One per request. Its text comes partly from what the customer wrote: it is
-- untrusted wherever it goes on.
CREATE TABLE work_pre_analyses (
    id               BIGSERIAL PRIMARY KEY,
    uuid             UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id  BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    conversation_id  BIGINT      NOT NULL,
    project_id       BIGINT      NOT NULL,
    status           TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready', 'failed', 'rejected')),
    -- Why it did not run: an error code such as WORK_AI_DISABLED.
    reason           TEXT        NOT NULL DEFAULT '' CHECK (char_length(reason) <= 100),
    summary          TEXT        NOT NULL DEFAULT '' CHECK (char_length(summary) <= 4000),
    module_id        BIGINT      NULL,
    files            TEXT[]      NOT NULL DEFAULT '{}' CHECK (cardinality(files) <= 20),
    acceptance       TEXT[]      NOT NULL DEFAULT '{}' CHECK (cardinality(acceptance) <= 20),
    questions        TEXT[]      NOT NULL DEFAULT '{}' CHECK (cardinality(questions) <= 20),
    estimate_kind    TEXT        NOT NULL DEFAULT '' CHECK (estimate_kind IN ('', 'story_points', 'time')),
    estimate_points  SMALLINT    NULL,
    estimate_seconds BIGINT      NULL,
    edited           BOOLEAN     NOT NULL DEFAULT false,
    edited_by        BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    generated_at     TIMESTAMPTZ NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_pre_analyses_request UNIQUE (organization_id, conversation_id),
    CONSTRAINT fk_work_pre_analyses_request FOREIGN KEY (conversation_id)
        REFERENCES work_requests (conversation_id) ON DELETE CASCADE,
    CONSTRAINT fk_work_pre_analyses_conversation FOREIGN KEY (organization_id, conversation_id)
        REFERENCES conversations (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_pre_analyses_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_pre_analyses_module FOREIGN KEY (organization_id, module_id)
        REFERENCES work_code_modules (organization_id, id) ON DELETE SET NULL (module_id)
);
CREATE INDEX idx_work_pre_analyses_project ON work_pre_analyses (organization_id, project_id);
CREATE TRIGGER trg_work_pre_analyses_updated BEFORE UPDATE ON work_pre_analyses
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
