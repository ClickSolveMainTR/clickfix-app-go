-- TMS-72: which work management data may go to an AI provider.
--
-- These rules sit below ai_policies, the switch of the whole organization.

-- NULL follows the privacy of the project: closed when private, open otherwise.
ALTER TABLE work_projects ADD COLUMN ai_enabled BOOLEAN NULL;

-- No row means the defaults below. An organization starts without an approved
-- provider, so nothing is sent until an administrator approves one.
CREATE TABLE work_ai_settings (
    organization_id BIGINT      PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    enabled         BOOLEAN     NOT NULL DEFAULT true,
    -- Text written by customers may be sent (always masked).
    customer_data   BOOLEAN     NOT NULL DEFAULT false,
    providers       TEXT[]      NOT NULL DEFAULT '{}'
        CONSTRAINT chk_work_ai_settings_providers CHECK (providers <@ ARRAY['anthropic', 'openai']),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER trg_work_ai_settings_updated BEFORE UPDATE ON work_ai_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
