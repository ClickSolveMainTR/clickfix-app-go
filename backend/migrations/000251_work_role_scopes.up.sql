-- TMS-8: roles on the organization reach its departments, so a new or deleted
-- department changes what people can reach. The other tables that shape access
-- bump the version since 000250.
CREATE CONSTRAINT TRIGGER trg_departments_authz_version
    AFTER INSERT OR DELETE ON departments
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();
