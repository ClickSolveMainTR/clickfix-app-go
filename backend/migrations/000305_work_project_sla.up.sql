-- TMS-52: the SLA policy of a project. It counts for the requests of the
-- project before every other policy; without one the department, brand,
-- company and conditions decide as before.
ALTER TABLE work_projects
    ADD COLUMN sla_policy_id BIGINT NULL,
    ADD CONSTRAINT fk_work_projects_sla_policy FOREIGN KEY (organization_id, sla_policy_id)
        REFERENCES sla_policies (organization_id, id) ON DELETE SET NULL (sla_policy_id);
CREATE INDEX idx_work_projects_sla_policy ON work_projects (organization_id, sla_policy_id) WHERE sla_policy_id IS NOT NULL;
