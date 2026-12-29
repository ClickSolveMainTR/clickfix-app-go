-- TMS-4: nested teams and direct department membership.
--
-- A team may sit under another team of the same organization, with no depth
-- limit. A sub-team is always in its parent's department; the use case keeps
-- the whole branch together and prevents cycles (LockTeamTree). Deleting a
-- team moves its sub-teams to the top level of their department.
--
-- department_members holds people who belong to a department directly, without
-- a team. A person can be in several departments and several teams. Roles are
-- not stored here.

ALTER TABLE teams ADD COLUMN parent_id BIGINT NULL;
ALTER TABLE teams ADD CONSTRAINT fk_teams_parent FOREIGN KEY (organization_id, parent_id)
    REFERENCES teams (organization_id, id) ON DELETE SET NULL (parent_id);
ALTER TABLE teams ADD CONSTRAINT chk_teams_parent CHECK (parent_id <> id);
CREATE INDEX idx_teams_parent ON teams (organization_id, parent_id) WHERE parent_id IS NOT NULL;

CREATE TABLE department_members (
    organization_id BIGINT      NOT NULL,
    department_id   BIGINT      NOT NULL,
    user_id         BIGINT      NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT pk_department_members PRIMARY KEY (organization_id, department_id, user_id),
    CONSTRAINT fk_department_members_department FOREIGN KEY (organization_id, department_id)
        REFERENCES departments (organization_id, id) ON DELETE CASCADE,
    -- Leaving the organization removes the member from every department.
    CONSTRAINT fk_department_members_member FOREIGN KEY (organization_id, user_id)
        REFERENCES organization_members (organization_id, user_id) ON DELETE CASCADE
);
CREATE INDEX idx_department_members_user ON department_members (organization_id, user_id);
