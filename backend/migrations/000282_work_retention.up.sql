-- TMS-83: how long work management keeps personal data, the job that destroys
-- what is older every six months, and the report it leaves.

-- A period in days per type of data; NULL keeps it forever. An organization
-- without a row, or with every period NULL, destroys nothing.
CREATE TABLE work_retention_policies (
    organization_id      BIGINT      PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    deleted_task_days    INT         NULL CHECK (deleted_task_days BETWEEN 30 AND 36500),
    time_entry_days      INT         NULL CHECK (time_entry_days BETWEEN 30 AND 36500),
    access_record_days   INT         NULL CHECK (access_record_days BETWEEN 30 AND 36500),
    channel_message_days INT         NULL CHECK (channel_message_days BETWEEN 30 AND 36500),
    departed_member_days INT         NULL CHECK (departed_member_days BETWEEN 30 AND 36500),
    next_run_at          TIMESTAMPTZ NULL,
    -- When the admins were told about the next run. Nothing is destroyed
    -- before that.
    notified_at          TIMESTAMPTZ NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_work_retention_policies_run CHECK (
        (next_run_at IS NOT NULL) = (num_nonnulls(deleted_task_days, time_entry_days, access_record_days, channel_message_days, departed_member_days) > 0)
        AND (notified_at IS NULL OR next_run_at IS NOT NULL))
);
CREATE INDEX idx_work_retention_policies_due ON work_retention_policies (next_run_at) WHERE next_run_at IS NOT NULL;
CREATE TRIGGER trg_work_retention_policies_updated BEFORE UPDATE ON work_retention_policies
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- One run: the periods it used and how much it destroyed. It names nobody and
-- is kept. Without finished_at the run goes on, possibly after a failure.
CREATE TABLE work_destruction_reports (
    id                   BIGSERIAL   PRIMARY KEY,
    uuid                 UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id      BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    -- The periods are counted back from here, also when the run is resumed.
    started_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at          TIMESTAMPTZ NULL,
    deleted_task_days    INT         NULL,
    time_entry_days      INT         NULL,
    access_record_days   INT         NULL,
    channel_message_days INT         NULL,
    departed_member_days INT         NULL,
    deleted_tasks        BIGINT      NOT NULL DEFAULT 0,
    task_files           BIGINT      NOT NULL DEFAULT 0,
    time_entries         BIGINT      NOT NULL DEFAULT 0,
    access_records       BIGINT      NOT NULL DEFAULT 0,
    channel_messages     BIGINT      NOT NULL DEFAULT 0,
    departed_members     BIGINT      NOT NULL DEFAULT 0
);
CREATE INDEX idx_work_destruction_reports_organization ON work_destruction_reports (organization_id, id DESC);
CREATE UNIQUE INDEX uq_work_destruction_reports_running ON work_destruction_reports (organization_id) WHERE finished_at IS NULL;

-- Who left an organization. left_at is NULL for somebody who came back after
-- being anonymized. Records of the audit log up to anonymized_at show no name.
CREATE TABLE work_departures (
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    user_id         BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    left_at         TIMESTAMPTZ NULL,
    anonymized_at   TIMESTAMPTZ NULL,
    PRIMARY KEY (organization_id, user_id),
    CONSTRAINT chk_work_departures_state CHECK (left_at IS NOT NULL OR anonymized_at IS NOT NULL)
);
CREATE INDEX idx_work_departures_due ON work_departures (organization_id, left_at) WHERE left_at IS NOT NULL;
CREATE INDEX idx_work_departures_user ON work_departures (user_id);

-- A trigger, so that no way of leaving is missed: removed, left, by SCIM or
-- with the account.
CREATE FUNCTION track_work_departure() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        -- No row when the organization or the user is being deleted.
        INSERT INTO work_departures (organization_id, user_id, left_at)
        SELECT o.id, u.id, now() FROM organizations o, users u
        WHERE o.id = OLD.organization_id AND u.id = OLD.user_id
        ON CONFLICT (organization_id, user_id) DO UPDATE SET left_at = excluded.left_at;
    ELSE
        DELETE FROM work_departures
        WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id AND anonymized_at IS NULL;
        UPDATE work_departures SET left_at = NULL
        WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER trg_organization_members_work_departure AFTER INSERT OR DELETE ON organization_members
    FOR EACH ROW EXECUTE FUNCTION track_work_departure();

-- Who left before this migration: when is not known, so the period starts now.
INSERT INTO work_departures (organization_id, user_id, left_at)
SELECT DISTINCT e.organization_id, e.actor_id, now()
FROM work_audit_events e
JOIN organizations o ON o.id = e.organization_id
JOIN users u ON u.id = e.actor_id
WHERE e.actor_type = 'user' AND NOT e.via_support
  AND NOT EXISTS (SELECT 1 FROM organization_members m WHERE m.organization_id = e.organization_id AND m.user_id = e.actor_id);

-- When the content of a deleted task was destroyed. The row stays: the next
-- number of a project is the largest one plus one.
ALTER TABLE work_tasks ADD COLUMN purged_at TIMESTAMPTZ NULL;
ALTER TABLE work_tasks ADD CONSTRAINT chk_work_tasks_purged CHECK (purged_at IS NULL OR deleted_at IS NOT NULL);
CREATE INDEX idx_work_tasks_unpurged ON work_tasks (organization_id, deleted_at) WHERE deleted_at IS NOT NULL AND purged_at IS NULL;
