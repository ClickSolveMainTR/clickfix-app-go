package usecase

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sso/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type plan struct{ err error }

func (p plan) Require(context.Context, int64, string) error { return p.err }
func (plan) RequireWritable(context.Context, int64) error   { return nil }
func (plan) CheckLimit(context.Context, int64, string, int64, int64) (entitlement.Decision, error) {
	return entitlement.Decision{Allowed: true}, nil
}

func TestEmailDomain(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"a@Example.com": "example.com", "a@b@example.com": "example.com", "@example.com": "", "example.com": "", "a@": "", "": ""} {
		if got := emailDomain(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestMemberMatchingAndDirectSignIn(t *testing.T) {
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	suffix := strings.ToLower(uuid.NewString()[:8])
	mine, foreign, pending := suffix+".example.test", suffix+"-other.example.test", suffix+"-pending.example.test"
	newOrg := func() (id int64, public uuid.UUID) {
		if e := pool.QueryRow(ctx, "INSERT INTO organizations(slug,name) VALUES($1,'Sign-in') RETURNING id,uuid", "sin-"+uuid.NewString()[:12]).Scan(&id, &public); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id=$1", id) })
		return id, public
	}
	org, orgUUID := newOrg()
	other, _ := newOrg()
	exec("INSERT INTO organization_sso(organization_id,enabled) VALUES($1,true),($2,true)", org, other)
	exec("INSERT INTO organization_sso_domains(organization_id,domain,verification_token,verified_at) VALUES($1,$2,'t',now()),($1,$3,'t',NULL),($4,$5,'t',now())", org, mine, pending, other, foreign)
	newUser := func(email string, orgs ...int64) (id int64) {
		if e := pool.QueryRow(ctx, "INSERT INTO users(email,password_hash,name,surname,status) VALUES($1,'x','T','T','active') RETURNING id", email).Scan(&id); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id=$1", id) })
		for _, o := range orgs {
			exec("INSERT INTO organization_members(organization_id,user_id,role_id) SELECT $1,$2,id FROM roles WHERE scope='tenant' AND organization_id IS NULL AND slug='agent'", o, id)
		}
		return id
	}
	s := &Service{Repo: repository.New(pool, db.New(pool)), Entitlements: plan{}}
	denied := func(name string, id identity) {
		t.Helper()
		if u, e := s.member(ctx, org, id); !errors.Is(e, pgx.ErrNoRows) {
			t.Errorf("%s accepted: %+v %v", name, u, e)
		}
	}
	direct := func(u db.SSOUserRow) bool {
		t.Helper()
		ok, e := s.directSignIn(ctx, org, u, u.Email)
		if e != nil {
			t.Fatal(e)
		}
		return ok
	}

	ali := newUser("ali@"+mine, org)
	u, e := s.member(ctx, org, identity{"ali-1", "ALI@" + mine})
	if e != nil || u.ID != ali || !direct(u) {
		t.Fatalf("member in verified domain: %+v %v", u, e)
	}
	// Later sign-ins use the subject, whatever the address says.
	if u, e = s.member(ctx, org, identity{"ali-1", ""}); e != nil || u.ID != ali {
		t.Fatalf("linked subject: %+v %v", u, e)
	}
	for _, vouched := range []string{"", "someone@" + mine} {
		if ok, e := s.directSignIn(ctx, org, u, vouched); e != nil || ok {
			t.Errorf("direct sign-in with vouched address %q: %v", vouched, e)
		}
	}
	denied("reassigned address", identity{"ali-2", "ali@" + mine})

	newUser("guest@"+foreign, org)
	denied("foreign domain", identity{"guest", "guest@" + foreign})
	newUser("early@"+pending, org)
	denied("unverified domain", identity{"early", "early@" + pending})
	newUser("outsider@"+mine, other)
	denied("non-member", identity{"outsider", "outsider@" + mine})
	denied("unknown account", identity{"nobody", "nobody@" + mine})
	newUser("silent@"+mine, org)
	denied("address not vouched for", identity{"silent", ""})
	off := newUser("off@"+mine, org)
	exec("INSERT INTO sso_identities(organization_id,user_id,external_id,active) VALUES($1,$2,'off-1',false)", org, off)
	denied("deprovisioned, same subject", identity{"off-1", "off@" + mine})
	denied("deprovisioned, new subject", identity{"off-2", "off@" + mine})
	disabled := newUser("disabled@"+mine, org)
	exec("UPDATE users SET status='disabled' WHERE id=$1", disabled)
	denied("disabled account", identity{"disabled", "disabled@" + mine})

	// SCIM can link any address; that must not open a panel session.
	victim := newUser("victim@"+foreign, org)
	exec("INSERT INTO sso_identities(organization_id,user_id,external_id) VALUES($1,$2,'victim')", org, victim)
	if u, e = s.member(ctx, org, identity{Subject: "victim"}); e != nil || direct(u) {
		t.Fatalf("SCIM link outside the domain: %+v %v", u, e)
	}
	// Platform access never comes from an organization's IdP; an ordinary
	// platform role (the sign-up default) does not matter.
	for slug, want := range map[string]bool{"cms_user": true, "super_admin": false} {
		id := newUser(slug+"@"+mine, org)
		exec("INSERT INTO user_roles(user_id,role_id) SELECT $1,id FROM roles WHERE slug=$2 AND scope='platform'", id, slug)
		if u, e = s.member(ctx, org, identity{slug, slug + "@" + mine}); e != nil || direct(u) != want {
			t.Errorf("%s: direct=%v %v", slug, direct(u), e)
		}
	}

	if got, e := s.Discover(ctx, "anyone@"+mine); e != nil || got != orgUUID {
		t.Fatalf("discover: %v %v", got, e)
	}
	if _, e := s.Discover(ctx, "early@"+pending); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatalf("unverified domain discovered: %v", e)
	}
	if _, e := s.Discover(ctx, "not-an-address"); !errors.Is(e, ErrInvalid) {
		t.Fatalf("malformed: %v", e)
	}
	s.Entitlements = plan{errors.New("no plan")}
	if _, e := s.Discover(ctx, "anyone@"+mine); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatalf("plan gate: %v", e)
	}
	s.Entitlements = plan{}
	exec("UPDATE organization_sso SET enabled=false WHERE organization_id=$1", org)
	if _, e := s.Discover(ctx, "anyone@"+mine); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatalf("disabled SSO discovered: %v", e)
	}
}
