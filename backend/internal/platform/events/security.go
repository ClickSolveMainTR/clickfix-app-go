package events

// Organization SSO events (TMS-3).
const (
	SecuritySSOConfigured     = "security.sso_configured"
	SecuritySSODomainAdded    = "security.sso_domain_added"
	SecuritySSODomainVerified = "security.sso_domain_verified"
	SecuritySSODomainRemoved  = "security.sso_domain_removed"
	SecuritySSOIdentityLinked = "security.sso_identity_linked"
)

func securityCatalogEvents() []string {
	return []string{SecuritySSOConfigured, SecuritySSODomainAdded, SecuritySSODomainVerified, SecuritySSODomainRemoved, SecuritySSOIdentityLinked}
}
