-- TMS-10: private projects. Only people named on a private project reach it:
-- what its owner department passes down and what teams or departments were
-- given on it is paused, not deleted, and counts again when the project stops
-- being private.

-- The private projects, for the access queries. Kept by the trigger function
-- below; no foreign key because the projects table comes with TMS-20.
CREATE TABLE work_private_projects (
    organization_id BIGINT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    project_id      BIGINT NOT NULL,
    PRIMARY KEY (organization_id, project_id)
);
CREATE CONSTRAINT TRIGGER trg_work_private_projects_authz_version
    AFTER INSERT OR UPDATE OR DELETE ON work_private_projects
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();

-- For the projects table (columns organization_id, id, privacy):
--   CREATE TRIGGER ... AFTER INSERT OR DELETE OR UPDATE OF privacy ON work_projects
--       FOR EACH ROW EXECUTE FUNCTION sync_work_project_privacy();
CREATE FUNCTION sync_work_project_privacy() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'DELETE' AND NEW.privacy = 'private' THEN
        INSERT INTO work_private_projects (organization_id, project_id)
        VALUES (NEW.organization_id, NEW.id) ON CONFLICT DO NOTHING;
    ELSIF TG_OP <> 'INSERT' THEN
        DELETE FROM work_private_projects
        WHERE organization_id = OLD.organization_id AND project_id = OLD.id;
    END IF;
    RETURN NULL;
END $$;

-- Whether a stored tuple gives nothing now because its project is private.
CREATE FUNCTION work_tuple_paused(org BIGINT, object_type TEXT, object_id BIGINT, subject_type TEXT)
RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
    SELECT $2 = 'project' AND $4 <> 'user' AND EXISTS (
        SELECT 1 FROM work_private_projects p WHERE p.organization_id = $1 AND p.project_id = $3)
$$;
