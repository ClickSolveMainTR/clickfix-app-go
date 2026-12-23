package usecase

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/oidc"
	"github.com/google/uuid"
)

const (
	ProviderGeneric = "generic"
	ProviderEntra   = "entra"
)

// identity is what a verified id_token says about the person. Email is empty
// when the provider does not vouch for it.
type identity struct {
	Subject string
	Email   string
}

// oidcDriver holds what differs between OIDC providers. To add a provider,
// implement it, register it in oidcDrivers and extend the CHECK constraint on
// organization_sso.provider.
type oidcDriver interface {
	// configure fills the issuer and endpoints from the admin's input.
	configure(ctx context.Context, client *http.Client, c *Config) error
	identity(claims oidc.Claims) identity
}

var oidcDrivers = map[string]oidcDriver{
	ProviderGeneric: genericDriver{},
	ProviderEntra:   entraDriver{},
}

// genericDriver works with any OpenID Provider. Endpoints typed in by hand are
// kept; when one is missing all of them come from the discovery document.
type genericDriver struct{}

func (genericDriver) configure(ctx context.Context, client *http.Client, c *Config) error {
	if !c.Enabled || c.AuthorizationURL != "" && c.TokenURL != "" && c.JWKSURL != "" {
		return nil
	}
	if !validURL(c.Issuer) {
		return ErrInvalid
	}
	m, e := oidc.Discover(ctx, client, c.Issuer)
	if e != nil {
		return ErrInvalid
	}
	c.Issuer, c.AuthorizationURL, c.TokenURL, c.JWKSURL = m.Issuer, m.AuthorizationEndpoint, m.TokenEndpoint, m.JWKSURI
	return nil
}

func (genericDriver) identity(claims oidc.Claims) identity {
	id := identity{Subject: claims.Subject}
	if claims.EmailVerified {
		id.Email = claims.Email
	}
	return id
}

const entraHost = "https://login.microsoftonline.com/"

// entraDriver is Microsoft Entra ID with a single-tenant issuer: the endpoints
// follow from the tenant id, so only that tenant's accounts are accepted.
type entraDriver struct{}

func (entraDriver) configure(_ context.Context, _ *http.Client, c *Config) error {
	if c.TenantID == "" && !c.Enabled {
		c.Issuer, c.AuthorizationURL, c.TokenURL, c.JWKSURL = "", "", "", ""
		return nil
	}
	// Aliases such as "common" would accept other companies' accounts.
	id, e := uuid.Parse(c.TenantID)
	if e != nil || id == uuid.Nil {
		return ErrInvalid
	}
	base := entraHost + id.String()
	c.Issuer = base + "/v2.0"
	c.AuthorizationURL = base + "/oauth2/v2.0/authorize"
	c.TokenURL = base + "/oauth2/v2.0/token"
	c.JWKSURL = base + "/discovery/v2.0/keys"
	return nil
}

// identity uses oid: it never changes and is the same in every app of the
// tenant, while sub differs per app registration. Entra sends no
// email_verified; the organization's own tenant is trusted for the address and
// the verified-domain check limits which addresses count.
func (entraDriver) identity(claims oidc.Claims) identity {
	email := claims.Email
	if email == "" {
		email = claims.PreferredUsername
	}
	return identity{Subject: claims.ObjectID, Email: email}
}

// entraTenant reads the tenant id back from the stored issuer.
func entraTenant(issuer string) string {
	u, e := url.Parse(issuer)
	if e != nil {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/v2.0")
}
