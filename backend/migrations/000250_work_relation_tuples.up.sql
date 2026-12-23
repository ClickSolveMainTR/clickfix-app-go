-- TMS-7: relation tuples of the work management module (Zanzibar style).
--
-- A row says that a subject has a relation on an object of the same
-- organization, for example user 5 is editor of project 12. The model that
-- gives relations their meaning is internal/modules/work/authz/model.fga.
-- Team and department memberships are not copied here; the authz package reads
-- them from teams, team_members and department_members.
--
-- object_id and subject_id have no foreign key because their table depends on
-- the type. Triggers below remove the tuples of deleted members, teams and
-- departments, so somebody who comes back does not get old access again.

CREATE TABLE work_relation_tuples (
    id               BIGSERIAL PRIMARY KEY,
    organization_id  BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    object_type      TEXT        NOT NULL,
    object_id        BIGINT      NOT NULL,
    relation         TEXT        NOT NULL,
    subject_type     TEXT        NOT NULL,
    subject_id       BIGINT      NOT NULL,
    -- '' = the subject itself, 'member' = the members of a team or department.
    subject_relation TEXT        NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_relation_tuples UNIQUE
        (organization_id, object_type, object_id, relation, subject_type, subject_id, subject_relation)
);
CREATE INDEX idx_work_relation_tuples_subject ON work_relation_tuples (organization_id, subject_type, subject_id);

-- Version of the organization's access data. Cached answers carry it, so they
-- die in the commit that changes the data, whoever writes it (API, SCIM,
-- onboarding, cascades).
CREATE TABLE work_authz_versions (
    organization_id BIGINT PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    version         BIGINT NOT NULL
);

CREATE FUNCTION bump_work_authz_version() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    org BIGINT;
BEGIN
    IF TG_OP = 'DELETE' THEN
        org := OLD.organization_id;
    ELSE
        org := NEW.organization_id;
    END IF;
    -- One bump per transaction is enough, also for a large member sync.
    IF EXISTS (
        SELECT 1 FROM work_authz_versions v
        WHERE v.organization_id = org AND v.xmin = pg_current_xact_id()::xid
    ) THEN
        RETURN NULL;
    END IF;
    -- No row when the organization itself is being deleted.
    INSERT INTO work_authz_versions (organization_id, version)
    SELECT o.id, 1 FROM organizations o WHERE o.id = org
    ON CONFLICT (organization_id) DO UPDATE SET version = work_authz_versions.version + 1;
    RETURN NULL;
END $$;

-- Deferred: the version row is locked only while the transaction commits.
CREATE CONSTRAINT TRIGGER trg_work_relation_tuples_authz_version
    AFTER INSERT OR UPDATE OR DELETE ON work_relation_tuples
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();
CREATE CONSTRAINT TRIGGER trg_teams_authz_version
    AFTER INSERT OR UPDATE OF parent_id, department_id OR DELETE ON teams
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();
CREATE CONSTRAINT TRIGGER trg_team_members_authz_version
    AFTER INSERT OR UPDATE OR DELETE ON team_members
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();
CREATE CONSTRAINT TRIGGER trg_department_members_authz_version
    AFTER INSERT OR UPDATE OR DELETE ON department_members
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();

CREATE FUNCTION drop_work_member_tuples() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM work_relation_tuples
    WHERE organization_id = OLD.organization_id AND subject_type = 'user' AND subject_id = OLD.user_id;
    RETURN NULL;
END $$;
CREATE TRIGGER trg_organization_members_drop_work_tuples AFTER DELETE ON organization_members
    FOR EACH ROW EXECUTE FUNCTION drop_work_member_tuples();

-- TG_ARGV[0] is the tuple type of the table.
CREATE FUNCTION drop_work_object_tuples() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM work_relation_tuples
    WHERE organization_id = OLD.organization_id
      AND ((object_type = TG_ARGV[0] AND object_id = OLD.id)
        OR (subject_type = TG_ARGV[0] AND subject_id = OLD.id));
    RETURN NULL;
END $$;
CREATE TRIGGER trg_teams_drop_work_tuples AFTER DELETE ON teams
    FOR EACH ROW EXECUTE FUNCTION drop_work_object_tuples('team');
CREATE TRIGGER trg_departments_drop_work_tuples AFTER DELETE ON departments
    FOR EACH ROW EXECUTE FUNCTION drop_work_object_tuples('department');
