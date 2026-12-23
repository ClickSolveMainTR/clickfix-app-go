-- Data-loss note: drops claimed/verified SSO domains and the provider choice.
DROP TABLE IF EXISTS organization_sso_domains;
ALTER TABLE organization_sso DROP COLUMN IF EXISTS provider;
