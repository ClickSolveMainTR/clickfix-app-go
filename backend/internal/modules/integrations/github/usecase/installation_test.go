package usecase

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func appService(t *testing.T, api string) (*Service, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	block := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	box := testGitHubBox(t)
	enc, err := box.Encrypt(string(block))
	if err != nil {
		t.Fatal(err)
	}
	repo := &githubSettingsRepo{row: db.GithubAppSetting{AppID: "4242", PrivateKeyEnc: pgtype.Text{String: enc, Valid: true}}}
	s := New(repo, box)
	s.API = api
	s.Now = func() time.Time { return time.Unix(1_800_000_000, 0) }
	return s, key
}

func TestRepositoryAccessAsksForAOneRepositoryToken(t *testing.T) {
	var key *rsa.PrivateKey
	var asked map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		claims := jwt.RegisteredClaims{}
		_, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
			jwt.WithValidMethods([]string{"RS256"}), jwt.WithTimeFunc(func() time.Time { return time.Unix(1_800_000_000, 0) }))
		if err != nil || claims.Issuer != "4242" {
			t.Errorf("app jwt: %v %q", err, claims.Issuer)
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/shop/installation":
			_, _ = w.Write([]byte(`{"id": 77}`))
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/77/access_tokens":
			_ = json.NewDecoder(r.Body).Decode(&asked)
			_, _ = w.Write([]byte(`{"token": "ghs_x"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s, k := appService(t, srv.URL)
	key = k

	tok, err := s.RepositoryAccess(context.Background(), "acme/shop", map[string]string{"contents": "read"})
	if err != nil || tok != "ghs_x" {
		t.Fatalf("token %q %v", tok, err)
	}
	if repos, _ := asked["repositories"].([]any); len(repos) != 1 || repos[0] != "shop" {
		t.Fatalf("repositories %v", asked["repositories"])
	}
	if perms, _ := asked["permissions"].(map[string]any); perms["contents"] != "read" || len(perms) != 1 {
		t.Fatalf("permissions %v", asked["permissions"])
	}
}

func TestRepositoryAccessWithoutInstallation(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	s, _ := appService(t, srv.URL)
	if _, err := s.RepositoryAccess(context.Background(), "acme/shop", map[string]string{"contents": "read"}); !errors.Is(err, ErrAppNotInstalled) {
		t.Fatalf("err %v", err)
	}
}

func TestRepositoryAccessNeedsAConfiguredApp(t *testing.T) {
	s := New(&githubSettingsRepo{}, testGitHubBox(t))
	if _, err := s.RepositoryAccess(context.Background(), "acme/shop", nil); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err %v", err)
	}
	if _, err := s.RepositoryAccess(context.Background(), "acme", nil); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("err %v", err)
	}
}
