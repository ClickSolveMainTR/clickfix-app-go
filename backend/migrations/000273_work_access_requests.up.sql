-- TMS-62: somebody asks for temporary access to a project they know the
-- address of. Approving makes them a temporary member of the project
-- (work_project_members), so nothing here gives access and the authz queries
-- do not read this table.
CREATE TABLE work_access_requests (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    -- What was asked for. project_id is NULL when the organization has no such
    -- project: the request is kept, so its absence tells nothing.
    project_uuid    UUID        NOT NULL,
    project_id      BIGINT      NULL,
    user_id         BIGINT      NOT NULL,
    role            TEXT        NOT NULL CHECK (role IN ('viewer', 'editor')),
    duration_days   INT         NOT NULL CHECK (duration_days BETWEEN 1 AND 30),
    reason          TEXT        NOT NULL CHECK (char_length(reason) BETWEEN 10 AND 500),
    status          TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at      TIMESTAMPTZ NULL,
    decided_by      BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    decision_reason TEXT        NULL CHECK (char_length(decision_reason) BETWEEN 1 AND 500),
    -- What was given, which may be less than was asked for.
    granted_role    TEXT        NULL CHECK (granted_role IN ('viewer', 'editor')),
    expires_at      TIMESTAMPTZ NULL,
    CONSTRAINT chk_work_access_requests_decision CHECK (
        (status = 'pending') = (decided_at IS NULL)
        AND (status = 'rejected') = (decision_reason IS NOT NULL)
        AND (status = 'approved') = (granted_role IS NOT NULL)
        AND (status = 'approved') = (expires_at IS NOT NULL)),
    CONSTRAINT fk_work_access_requests_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_access_requests_member FOREIGN KEY (organization_id, user_id)
        REFERENCES organization_members (organization_id, user_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_work_access_requests_pending ON work_access_requests (organization_id, user_id, project_uuid)
    WHERE status = 'pending';
CREATE INDEX idx_work_access_requests_user ON work_access_requests (organization_id, user_id, id DESC);
CREATE INDEX idx_work_access_requests_project ON work_access_requests (organization_id, project_id, id DESC);
