-- TMS-3: e-mail domains an organization proved it owns (DNS TXT). Only a
-- verified domain may match IdP accounts to existing members.
ALTER TABLE organization_sso ADD COLUMN provider TEXT NOT NULL DEFAULT 'generic'
 CONSTRAINT organization_sso_provider_chk CHECK(provider IN ('generic','entra'));
CREATE TABLE organization_sso_domains (
 id BIGSERIAL PRIMARY KEY, uuid UUID NOT NULL DEFAULT gen_random_uuid() UNIQUE,
 organization_id BIGINT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
 domain TEXT NOT NULL CHECK(domain = lower(domain) AND length(domain) BETWEEN 3 AND 253),
 verification_token TEXT NOT NULL, verified_at TIMESTAMPTZ NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 UNIQUE(organization_id,domain)
);
-- Several organizations may claim a domain; only one can hold it verified.
CREATE UNIQUE INDEX uq_organization_sso_domains_verified ON organization_sso_domains(domain) WHERE verified_at IS NOT NULL;
CREATE TRIGGER trg_organization_sso_domains_updated BEFORE UPDATE ON organization_sso_domains FOR EACH ROW EXECUTE FUNCTION set_updated_at();
