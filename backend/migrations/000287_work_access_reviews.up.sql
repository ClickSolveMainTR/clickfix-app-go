-- TMS-88: every quarter the managers of a department review what its members
-- can see. Nothing here gives or takes access: the reviewer uses the ordinary
-- role and membership endpoints.

-- Off until an admin turns it on. next_run_at is the start of a quarter (UTC).
CREATE TABLE work_access_review_settings (
    organization_id BIGINT      PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    enabled         BOOLEAN     NOT NULL,
    next_run_at     TIMESTAMPTZ NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_work_access_review_settings_run CHECK (enabled = (next_run_at IS NOT NULL))
);
CREATE INDEX idx_work_access_review_settings_due ON work_access_review_settings (next_run_at) WHERE enabled;
CREATE TRIGGER trg_work_access_review_settings_updated BEFORE UPDATE ON work_access_review_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- One review: the members of one department in one quarter. Without a
-- department it is about the people who are in none. The status follows from
-- the rows (see ListWorkAccessReviews), so somebody who leaves the
-- organization keeps no review open.
CREATE TABLE work_access_reviews (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    department_id   BIGINT      NULL,
    -- First day of the quarter.
    period          DATE        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL,
    due_at          TIMESTAMPTZ NOT NULL,
    CONSTRAINT uq_work_access_reviews_org_id UNIQUE (organization_id, id),
    CONSTRAINT uq_work_access_reviews_period UNIQUE NULLS NOT DISTINCT (organization_id, period, department_id),
    CONSTRAINT chk_work_access_reviews_due CHECK (due_at > created_at),
    CONSTRAINT fk_work_access_reviews_department FOREIGN KEY (organization_id, department_id)
        REFERENCES departments (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_access_reviews_department ON work_access_reviews (organization_id, department_id);

-- The people of a review as they were when it was made.
CREATE TABLE work_access_review_people (
    organization_id BIGINT      NOT NULL,
    review_id       BIGINT      NOT NULL,
    user_id         BIGINT      NOT NULL,
    reviewed_at     TIMESTAMPTZ NULL,
    reviewed_by     BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    PRIMARY KEY (organization_id, review_id, user_id),
    CONSTRAINT chk_work_access_review_people_reviewed CHECK (reviewed_by IS NULL OR reviewed_at IS NOT NULL),
    CONSTRAINT fk_work_access_review_people_review FOREIGN KEY (organization_id, review_id)
        REFERENCES work_access_reviews (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_access_review_people_member FOREIGN KEY (organization_id, user_id)
        REFERENCES organization_members (organization_id, user_id) ON DELETE CASCADE
);
CREATE INDEX idx_work_access_review_people_user ON work_access_review_people (organization_id, user_id);
