-- CF-296: the morning summary of work management. An organization turns it
-- on; until then nothing is sent and nothing is kept.
CREATE TABLE work_morning_summary_settings (
    organization_id BIGINT      PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    enabled         BOOLEAN     NOT NULL DEFAULT false,
    -- The working day in the organization's time zone: the summary goes at
    -- start_hour and covers what came after end_hour of the last working day.
    start_hour      SMALLINT    NOT NULL DEFAULT 9,
    end_hour        SMALLINT    NOT NULL DEFAULT 18,
    -- The last day a summary was made, in the organization's time zone.
    last_sent_on    DATE        NULL,
    updated_by      BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_work_morning_summary_hours CHECK (start_hour BETWEEN 0 AND 23 AND end_hour BETWEEN 1 AND 24 AND start_hour < end_hour)
);
CREATE TRIGGER trg_work_morning_summary_settings_updated_at BEFORE UPDATE ON work_morning_summary_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- One summary a day for an organization: its night. What each person sees
-- in it is worked out when they read it, with their own access.
CREATE TABLE work_morning_summaries (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    day             DATE        NOT NULL,
    window_start    TIMESTAMPTZ NOT NULL,
    window_end      TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_morning_summaries_day UNIQUE (organization_id, day),
    CONSTRAINT chk_work_morning_summaries_window CHECK (window_start < window_end)
);
