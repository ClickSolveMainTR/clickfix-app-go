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

// Entra settings are saved from the tenant id alone and the account is matched
// by oid, never by the per-application sub.
func TestEntraSaveAndSignInByObjectID(t *testing.T) {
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
	var org int64
	var orgUUID uuid.UUID
	if e = pool.QueryRow(ctx, "INSERT INTO organizations(slug,name) VALUES($1,'Entra') RETURNING id,uuid", "entra-"+uuid.NewString()[:12]).Scan(&org, &orgUUID); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id=$1", org) })
	box, e := crypto.NewSecretBox(strings.Repeat("x", 32))
	if e != nil {
		t.Fatal(e)
	}
	tokens, e := jwt.NewManager("sso-test-secret", 15*time.Minute, 24*time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	var claims jwtlib.MapClaims
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/keys" {
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kid": "k", "kty": "RSA", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}})
			return
		}
		token := jwtlib.NewWithClaims(jwtlib.SigningMethodRS256, claims)
		token.Header["kid"] = "k"
		raw, e := token.SignedString(key)
		if e != nil {
			t.Error(e)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": raw})
	}))
	defer srv.Close()
	s := &usecase.Service{Repo: repository.New(pool, db.New(pool)), Box: box, Tokens: tokens, Entitlements: entitled{}, BaseURL: "https://support.example.test/api", HTTP: srv.Client()}

	const tenant = "11111111-2222-3333-4444-555555555555"
	saved, e := s.Save(ctx, org, usecase.Config{Protocol: "oidc", Provider: "entra", TenantID: tenant, Enabled: true, ClientID: "app"})
	if e != nil || saved.Provider != "entra" || saved.TenantID != tenant || !strings.HasPrefix(saved.TokenURL, "https://login.microsoftonline.com/"+tenant+"/") {
		t.Fatalf("saved %+v %v", saved, e)
	}
	var configured int
	if e = pool.QueryRow(ctx, "SELECT count(*) FROM outbox_events WHERE organization_id=$1 AND event_name='security.sso_configured'", org).Scan(&configured); e != nil || configured != 1 {
		t.Fatalf("outbox events configured=%d %v", configured, e)
	}
	// Only the key and token hosts are faked; the issuer stays Entra's.
	if _, e = pool.Exec(ctx, "UPDATE organization_sso SET token_url=$2,jwks_url=$3 WHERE organization_id=$1", org, srv.URL+"/token", srv.URL+"/keys"); e != nil {
		t.Fatal(e)
	}
	in := usecase.SCIMUser{ExternalID: "object-1", UserName: uuid.NewString() + "@example.test"}
	if _, e = s.Provision(ctx, org, in); e != nil {
		t.Fatal(e)
	}
	login := func(issuer, sub, oid string, extra ...any) error {
		start, e := s.Start(ctx, orgUUID, "192.0.2.1:1")
		if e != nil {
			t.Fatal(e)
		}
		u, e := url.Parse(start.AuthorizationURL)
		if e != nil {
			t.Fatal(e)
		}
		claims = jwtlib.MapClaims{"iss": issuer, "sub": sub, "aud": "app", "nonce": u.Query().Get("nonce"), "exp": time.Now().Add(time.Minute).Unix()}
		if oid != "" {
			claims["oid"] = oid
		}
		for i := 0; i+1 < len(extra); i += 2 {
			claims[extra[i].(string)] = extra[i+1]
		}
		_, e = s.Complete(ctx, orgUUID, start.State, "code", "oidc", "192.0.2.1:1", nil)
		return e
	}
	if e := login(saved.Issuer, "pairwise", "object-1"); e != nil {
		t.Fatalf("oid sign-in: %v", e)
	}
	if login(saved.Issuer, "object-1", "object-2") == nil || login(saved.Issuer, "object-1", "") == nil {
		t.Fatal("sub accepted instead of oid")
	}
	if login("https://login.microsoftonline.com/99999999-2222-3333-4444-555555555555/v2.0", "pairwise", "object-1") == nil {
		t.Fatal("another tenant accepted")
	}

	// A member is linked by address only when Entra confirms the domain owner.
	domain := strings.ToLower(uuid.NewString()[:8]) + ".example.test"
	if _, e = pool.Exec(ctx, "INSERT INTO organization_sso_domains(organization_id,domain,verification_token,verified_at) VALUES($1,$2,'t',now())", org, domain); e != nil {
		t.Fatal(e)
	}
	member := func(name string) string {
		t.Helper()
		var id int64
		if e := pool.QueryRow(ctx, "INSERT INTO users(email,password_hash,name,surname,status) VALUES($1,'x','T','T','active') RETURNING id", name+"@"+domain).Scan(&id); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id=$1", id) })
		if _, e := pool.Exec(ctx, "INSERT INTO organization_members(organization_id,user_id,role_id) SELECT $1,$2,id FROM roles WHERE scope='tenant' AND organization_id IS NULL AND slug='agent'", org, id); e != nil {
			t.Fatal(e)
		}
		return name + "@" + domain
	}
	unconfirmed := member("unconfirmed")
	for _, extra := range [][]any{
		{"email", unconfirmed},
		{"email", unconfirmed, "email_verified", true},
		{"email", unconfirmed, "xms_edov", false},
		{"email", unconfirmed, "xms_edov", "0"},
		{"preferred_username", unconfirmed, "xms_edov", true},
	} {
		if login(saved.Issuer, "pairwise", "object-3", extra...) == nil {
			t.Fatalf("linked without a confirmed address: %v", extra)
		}
	}
	for i, edov := range []any{true, "true", "1", 1} {
		id := string(rune('a' + i))
		if e := login(saved.Issuer, "pairwise", "confirmed-"+id, "email", member(id), "xms_edov", edov); e != nil {
			t.Errorf("xms_edov=%v: %v", edov, e)
		}
	}
}
