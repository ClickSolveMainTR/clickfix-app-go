-- CF-295: the night agent. A project turns it on (can_manage); until then
-- nothing runs. It works on requests that came outside working hours and
-- whose pre-analysis is ready: it opens a branch and a draft pull request in
-- the project's linked repository and writes the outcome to the request's
-- tasks. It never merges or deploys.
CREATE TABLE work_night_agent_settings (
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    enabled         BOOLEAN     NOT NULL DEFAULT false,
    -- The approved AI provider the agent runs on: anthropic runs on Anthropic
    -- Managed Agents, any other in the customer's own GitHub Actions.
    provider        TEXT        NOT NULL DEFAULT 'anthropic' CHECK (provider IN ('anthropic', 'openai')),
    -- Spending limits: runs a night, minutes and list cost (US cents) a run.
    max_runs        SMALLINT    NOT NULL DEFAULT 3 CHECK (max_runs BETWEEN 1 AND 20),
    max_minutes     SMALLINT    NOT NULL DEFAULT 30 CHECK (max_minutes BETWEEN 5 AND 120),
    max_cost_cents  INTEGER     NOT NULL DEFAULT 500 CHECK (max_cost_cents BETWEEN 50 AND 5000),
    updated_by      BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, project_id),
    CONSTRAINT fk_work_night_agent_settings_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);

-- One run per request. Its text comes partly from what the customer wrote: it
-- is untrusted wherever it goes on.
CREATE TABLE work_night_agent_runs (
    id                  BIGSERIAL   PRIMARY KEY,
    uuid                UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id     BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    project_id          BIGINT      NOT NULL,
    conversation_id     BIGINT      NOT NULL,
    status              TEXT        NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'succeeded', 'failed')),
    -- Why it failed: a short code such as budget_reached or no_permission.
    reason              TEXT        NOT NULL DEFAULT '' CHECK (char_length(reason) <= 100),
    runner              TEXT        NOT NULL CHECK (runner IN ('managed_agents', 'github_actions')),
    provider            TEXT        NOT NULL,
    repository          TEXT        NOT NULL DEFAULT '',
    -- The Managed Agents session, or empty for GitHub Actions.
    external_id         TEXT        NOT NULL DEFAULT '',
    -- GitHub Actions reports back with this token; only its hash is kept.
    callback_hash       TEXT        NOT NULL DEFAULT '',
    branch              TEXT        NOT NULL DEFAULT '' CHECK (char_length(branch) <= 250),
    pull_request_url    TEXT        NOT NULL DEFAULT '' CHECK (char_length(pull_request_url) <= 500),
    preview_url         TEXT        NOT NULL DEFAULT '' CHECK (char_length(preview_url) <= 500),
    summary             TEXT        NOT NULL DEFAULT '' CHECK (char_length(summary) <= 4000),
    tests               TEXT        NOT NULL DEFAULT '' CHECK (char_length(tests) <= 4000),
    cost_cents          INTEGER     NOT NULL DEFAULT 0,
    deadline            TIMESTAMPTZ NOT NULL,
    finished_at         TIMESTAMPTZ NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_night_agent_runs_request UNIQUE (organization_id, conversation_id),
    CONSTRAINT fk_work_night_agent_runs_conversation FOREIGN KEY (organization_id, conversation_id)
        REFERENCES conversations (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_night_agent_runs_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_night_agent_runs_running ON work_night_agent_runs (status, deadline) WHERE status = 'running';
CREATE INDEX idx_work_night_agent_runs_project ON work_night_agent_runs (organization_id, project_id, created_at DESC);
CREATE TRIGGER trg_work_night_agent_runs_updated BEFORE UPDATE ON work_night_agent_runs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
