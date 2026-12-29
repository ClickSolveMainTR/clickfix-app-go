package usecase_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sso/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sso/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/crypto"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// idp is a fake OpenID Provider with its own signing key.
type idp struct {
	url    string
	client *http.Client
	claims jwtlib.MapClaims
}

func newIDP(t *testing.T) *idp {
	t.Helper()
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	p := &idp{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/keys" {
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kid": "k", "kty": "RSA", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}})
			return
		}
		token := jwtlib.NewWithClaims(jwtlib.SigningMethodRS256, p.claims)
		token.Header["kid"] = "k"
		raw, e := token.SignedString(key)
		if e != nil {
			t.Error(e)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": raw})
	}))
	t.Cleanup(srv.Close)
	p.url, p.client = srv.URL, srv.Client()
	return p
}

func (p *idp) config() usecase.Config {
	return usecase.Config{Protocol: "oidc", Provider: "generic", Enabled: true, Issuer: p.url, ClientID: "app", AuthorizationURL: p.url + "/authorize", TokenURL: p.url + "/token", JWKSURL: p.url + "/keys"}
}

// trustEnv is an organization whose verified domain was approved for idp.
type trustEnv struct {
	t      *testing.T
	pool   *pgxpool.Pool
	s      *usecase.Service
	tokens *jwt.Manager
	idp    *idp
	org    int64
	public uuid.UUID
	domain string
	users  map[string]uuid.UUID
}

func newTrustEnv(t *testing.T) *trustEnv {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	pool, e := pgxpool.New(ctx, dbURL)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(pool.Close)
	box, e := crypto.NewSecretBox(strings.Repeat("x", 32))
	if e != nil {
		t.Fatal(e)
	}
	tokens, e := jwt.NewManager("sso-test-secret", 15*time.Minute, 24*time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	v := &trustEnv{t: t, pool: pool, tokens: tokens, idp: newIDP(t), domain: strings.ToLower(uuid.NewString()[:8]) + ".example.test", users: map[string]uuid.UUID{}}
	v.s = &usecase.Service{Repo: repository.New(pool, db.New(pool)), Box: box, Tokens: tokens, Entitlements: entitled{}, BaseURL: "https://support.example.test/api", HTTP: v.idp.client}
	if e = pool.QueryRow(ctx, "INSERT INTO organizations(slug,name) VALUES($1,'Trust') RETURNING id,uuid", "trust-"+uuid.NewString()[:12]).Scan(&v.org, &v.public); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id=$1", v.org) })
	for name, role := range map[string]string{"owner": "owner", "admin": "admin", "member": "agent", "late": "agent"} {
		var id int64
		var public uuid.UUID
		if e = pool.QueryRow(ctx, "INSERT INTO users(email,password_hash,name,surname,status) VALUES($1,'x','T','T','active') RETURNING id,uuid", name+"@"+v.domain).Scan(&id, &public); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id=$1", id) })
		if _, e = pool.Exec(ctx, "INSERT INTO organization_members(organization_id,user_id,role_id) SELECT $1,$2,id FROM roles WHERE scope='tenant' AND organization_id IS NULL AND slug=$3", v.org, id, role); e != nil {
			t.Fatal(e)
		}
		v.users[name] = public
	}
	v.save(v.idp.config())
	if _, e = pool.Exec(ctx, "INSERT INTO organization_sso_domains(organization_id,domain,verification_token,verified_at) VALUES($1,$2,'t',now())", v.org, v.domain); e != nil {
		t.Fatal(e)
	}
	return v
}

func (v *trustEnv) save(c usecase.Config) {
	v.t.Helper()
	if _, e := v.s.Save(context.Background(), v.org, c); e != nil {
		v.t.Fatal(e)
	}
}

// signIn runs the whole flow against p and returns the account it resolved to.
func (v *trustEnv) signIn(p *idp, issuer, subject, name string) (account uuid.UUID, direct bool, err error) {
	v.t.Helper()
	ctx := context.Background()
	v.s.HTTP = p.client
	start, e := v.s.Start(ctx, v.public, "192.0.2.1:1")
	if e != nil {
		v.t.Fatal(e)
	}
	u, e := url.Parse(start.AuthorizationURL)
	if e != nil {
		v.t.Fatal(e)
	}
	p.claims = jwtlib.MapClaims{"iss": issuer, "sub": subject, "aud": "app", "email": name + "@" + v.domain, "email_verified": true, "nonce": u.Query().Get("nonce"), "exp": time.Now().Add(time.Minute).Unix()}
	out, e := v.s.Complete(ctx, v.public, start.State, "code", "oidc", "192.0.2.1:1", nil)
	if e != nil {
		return uuid.Nil, false, e
	}
	claims, e := v.tokens.ParseAccess(out.AccessToken)
	if e != nil {
		v.t.Fatal(e)
	}
	return uuid.MustParse(claims.Subject), out.DirectSignIn, nil
}

// untrusted asserts that p can neither link an account nor open a session.
func (v *trustEnv) untrusted(p *idp, issuer string) {
	v.t.Helper()
	for _, name := range []string{"owner", "member"} {
		if _, direct, e := v.signIn(p, issuer, "new-"+name, name); e == nil {
			v.t.Errorf("%s linked to a new subject (direct=%v)", name, direct)
		}
		if _, direct, e := v.signIn(p, issuer, name+"-1", name); e == nil && direct {
			v.t.Errorf("%s: direct sign-in through the linked subject", name)
		}
	}
	if account, direct, e := v.signIn(p, issuer, "late-1", "late"); e == nil {
		v.t.Errorf("member without a link was linked: %v direct=%v", account, direct)
	}
}

func (v *trustEnv) linkOwnerAndMember() {
	v.t.Helper()
	for _, name := range []string{"owner", "member"} {
		if account, direct, e := v.signIn(v.idp, v.idp.url, name+"-1", name); e != nil || !direct || account != v.users[name] {
			v.t.Fatalf("%s with the approved provider: %v direct=%v %v", name, account, direct, e)
		}
	}
}

func TestProviderChangeSuspendsVerifiedDomains(t *testing.T) {
	v := newTrustEnv(t)
	v.linkOwnerAndMember()
	other := newIDP(t)
	v.save(other.config())
	v.untrusted(other, other.url)

	// The owner approves the new provider by verifying the domain again.
	var domain uuid.UUID
	if e := v.pool.QueryRow(context.Background(), "SELECT uuid FROM organization_sso_domains WHERE organization_id=$1", v.org).Scan(&domain); e != nil {
		t.Fatal(e)
	}
	v.s.LookupTXT = func(context.Context, string) ([]string, error) { return []string{"clickfix-sso-verification=t"}, nil }
	if d, e := v.s.VerifyDomain(context.Background(), v.org, domain); e != nil || d.VerifiedAt == nil {
		t.Fatalf("verify again: %+v %v", d, e)
	}
	if account, direct, e := v.signIn(other, other.url, "late-1", "late"); e != nil || !direct || account != v.users["late"] {
		t.Fatalf("approved again: %v direct=%v %v", account, direct, e)
	}
}

func TestEndpointChangeSuspendsVerifiedDomains(t *testing.T) {
	v := newTrustEnv(t)
	v.linkOwnerAndMember()
	other := newIDP(t)
	c := v.idp.config()
	c.TokenURL, c.JWKSURL = other.url+"/token", other.url+"/keys"
	v.save(c)
	v.untrusted(other, v.idp.url)
}

func TestProvisionedLinkNeedsMatchingAddress(t *testing.T) {
	v := newTrustEnv(t)
	for _, name := range []string{"owner", "member"} {
		if _, e := v.s.Provision(context.Background(), v.org, usecase.SCIMUser{ExternalID: "scim-" + name, UserName: name + "@" + v.domain}); e != nil {
			t.Fatal(e)
		}
		if _, direct, e := v.signIn(v.idp, v.idp.url, "scim-"+name, "admin"); e == nil && direct {
			t.Errorf("direct sign-in to %s with another person's address", name)
		}
		if account, direct, e := v.signIn(v.idp, v.idp.url, "scim-"+name, name); e != nil || !direct || account != v.users[name] {
			t.Errorf("provisioned %s with the right address: %v direct=%v %v", name, account, direct, e)
		}
	}
}

// Saving settings that do not change who vouches for people keeps the domains.
func TestUnrelatedSaveKeepsVerifiedDomains(t *testing.T) {
	v := newTrustEnv(t)
	c := v.idp.config()
	c.IPAllowlist, c.ClientSecret = []string{"192.0.2.0/24"}, "rotated"
	v.save(c)
	v.linkOwnerAndMember()
}
