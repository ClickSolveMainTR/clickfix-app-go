package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/oidc"
)

const testTenant = "11111111-2222-3333-4444-555555555555"

func TestEntraConfigure(t *testing.T) {
	t.Parallel()
	// Endpoints sent by the client are ignored.
	c := Config{Enabled: true, TenantID: testTenant, Issuer: "https://evil.example", TokenURL: "https://evil.example/token"}
	if e := (entraDriver{}).configure(context.Background(), nil, &c); e != nil {
		t.Fatal(e)
	}
	base := "https://login.microsoftonline.com/" + testTenant
	if c.Issuer != base+"/v2.0" || c.AuthorizationURL != base+"/oauth2/v2.0/authorize" || c.TokenURL != base+"/oauth2/v2.0/token" || c.JWKSURL != base+"/discovery/v2.0/keys" {
		t.Fatalf("endpoints %+v", c)
	}
	if got := entraTenant(c.Issuer); got != testTenant {
		t.Fatalf("tenant %q", got)
	}
	for _, tenant := range []string{"", "common", "organizations", "example.com", testTenant + "/x", "00000000-0000-0000-0000-000000000000"} {
		if e := (entraDriver{}).configure(context.Background(), nil, &Config{Enabled: true, TenantID: tenant}); !errors.Is(e, ErrInvalid) {
			t.Errorf("tenant %q accepted: %v", tenant, e)
		}
	}
	if e := (entraDriver{}).configure(context.Background(), nil, &Config{}); e != nil {
		t.Fatalf("disabled draft: %v", e)
	}
}

func TestGenericConfigure(t *testing.T) {
	t.Parallel()
	calls := 0
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/.well-known/openid-configuration" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(oidc.Metadata{Issuer: srv.URL, AuthorizationEndpoint: srv.URL + "/a", TokenEndpoint: srv.URL + "/t", JWKSURI: srv.URL + "/k"})
	}))
	defer srv.Close()
	d := genericDriver{}
	manual := Config{Enabled: true, Issuer: srv.URL, AuthorizationURL: "https://x/a", TokenURL: "https://x/t", JWKSURL: "https://x/k"}
	if e := d.configure(context.Background(), srv.Client(), &manual); e != nil || calls != 0 || manual.TokenURL != "https://x/t" {
		t.Fatalf("manual endpoints changed: %+v calls=%d %v", manual, calls, e)
	}
	found := Config{Enabled: true, Issuer: srv.URL}
	if e := d.configure(context.Background(), srv.Client(), &found); e != nil || found.AuthorizationURL != srv.URL+"/a" || found.TokenURL != srv.URL+"/t" || found.JWKSURL != srv.URL+"/k" {
		t.Fatalf("discovery: %+v %v", found, e)
	}
	for _, issuer := range []string{"", "http://idp.example.com", srv.URL + "/missing"} {
		if e := d.configure(context.Background(), srv.Client(), &Config{Enabled: true, Issuer: issuer}); !errors.Is(e, ErrInvalid) {
			t.Errorf("issuer %q accepted: %v", issuer, e)
		}
	}
}

func TestDriverIdentity(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, provider string
		claims         oidc.Claims
		want           identity
	}{
		{"generic verified", ProviderGeneric, oidc.Claims{Subject: "s", Email: "a@example.com", EmailVerified: true}, identity{"s", "a@example.com"}},
		{"generic unverified", ProviderGeneric, oidc.Claims{Subject: "s", Email: "a@example.com"}, identity{"s", ""}},
		{"entra email", ProviderEntra, oidc.Claims{Subject: "s", ObjectID: "o", Email: "a@example.com", DomainOwnerVerified: true}, identity{"o", "a@example.com"}},
		{"entra domain owner not confirmed", ProviderEntra, oidc.Claims{Subject: "s", ObjectID: "o", Email: "a@example.com", EmailVerified: true}, identity{"o", ""}},
		{"entra without oid", ProviderEntra, oidc.Claims{Subject: "s"}, identity{}},
	} {
		if got := oidcDrivers[c.provider].identity(c.claims); got != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}
