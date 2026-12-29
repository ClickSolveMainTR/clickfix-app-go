-- TMS-10: company-wide projects and the organization owner.
--
-- Members see internal projects and owners manage every project. The authz
-- queries read both from organization_members, organization_member_roles and
-- work_projects, so changes there must end cached answers too. A new
-- membership always gets a row in organization_member_roles (000039).
CREATE CONSTRAINT TRIGGER trg_organization_member_roles_authz_version
    AFTER INSERT OR UPDATE OR DELETE ON organization_member_roles
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();
CREATE CONSTRAINT TRIGGER trg_work_projects_authz_version
    AFTER INSERT OR UPDATE OF privacy OR DELETE ON work_projects
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();
