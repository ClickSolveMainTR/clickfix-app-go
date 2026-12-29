package usecase_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sso/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sso/usecase"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNormalizeDomain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, want string }{
		{" Example.COM. ", "example.com"}, {"çiçek.com.tr", "xn--iek-1lab.com.tr"},
		{"", ""}, {"localhost", ""}, {"192.0.2.1", ""}, {"a@example.com", ""}, {"https://example.com", ""}, {"a..com", ""}, {"*.example.com", ""},
	} {
		got, e := usecase.NormalizeDomain(c.in)
		if got != c.want || (e != nil) != (c.want == "") {
			t.Errorf("%q: got %q, %v", c.in, got, e)
		}
	}
}

func TestDomainVerificationAndTenantIsolation(t *testing.T) {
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
	newOrg := func() int64 {
		var id int64
		if e := pool.QueryRow(ctx, "INSERT INTO organizations(slug,name) VALUES($1,'SSO domains') RETURNING id", "ssod-"+uuid.NewString()[:12]).Scan(&id); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id=$1", id) })
		return id
	}
	a, b := newOrg(), newOrg()
	txt := map[string][]string{}
	s := &usecase.Service{Repo: repository.New(pool, db.New(pool)), Entitlements: entitled{}, LookupTXT: func(_ context.Context, name string) ([]string, error) { return txt[name], nil }}
	name := strings.ToLower(uuid.NewString()[:12]) + ".example.test"

	da, e := s.AddDomain(ctx, a, name)
	if e != nil || da.VerifiedAt != nil {
		t.Fatalf("add: %+v %v", da, e)
	}
	db2, e := s.AddDomain(ctx, b, name)
	if e != nil || db2.TXTValue == da.TXTValue {
		t.Fatalf("second claim: %+v %v", db2, e)
	}
	// The other organization's record must not prove ownership.
	txt[da.TXTName] = []string{"v=spf1 -all", db2.TXTValue}
	if v, e := s.VerifyDomain(ctx, a, da.UUID); e != nil || v.VerifiedAt != nil {
		t.Fatalf("verified without own record: %+v %v", v, e)
	}
	txt[da.TXTName] = []string{da.TXTValue, db2.TXTValue}
	if v, e := s.VerifyDomain(ctx, a, da.UUID); e != nil || v.VerifiedAt == nil {
		t.Fatalf("verify: %+v %v", v, e)
	}
	var pe *pgconn.PgError
	if _, e := s.VerifyDomain(ctx, b, db2.UUID); !errors.As(e, &pe) || pe.Code != "23505" {
		t.Fatalf("domain verified twice: %v", e)
	}
	// Tenant isolation: b cannot see, verify or remove a's row.
	if rows, e := s.Domains(ctx, b); e != nil || len(rows) != 1 || rows[0].UUID != db2.UUID {
		t.Fatalf("list leaked: %+v %v", rows, e)
	}
	if _, e := s.VerifyDomain(ctx, b, da.UUID); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatalf("cross-tenant verify: %v", e)
	}
	if e := s.RemoveDomain(ctx, b, da.UUID); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatalf("cross-tenant remove: %v", e)
	}
	var added, verified int
	if e := pool.QueryRow(ctx, "SELECT count(*) FILTER (WHERE event_name='security.sso_domain_added'), count(*) FILTER (WHERE event_name='security.sso_domain_verified') FROM outbox_events WHERE organization_id=$1", a).Scan(&added, &verified); e != nil || added != 1 || verified != 1 {
		t.Fatalf("outbox events added=%d verified=%d %v", added, verified, e)
	}
	if e := s.RemoveDomain(ctx, a, da.UUID); e != nil {
		t.Fatal(e)
	}
	if v, e := s.VerifyDomain(ctx, b, db2.UUID); e != nil || v.VerifiedAt == nil {
		t.Fatalf("released domain not verifiable: %+v %v", v, e)
	}
}
