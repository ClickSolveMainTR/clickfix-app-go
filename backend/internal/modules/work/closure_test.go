package work_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/auth/identity"
	authrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/auth/repository"
	authusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/auth/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	bulkadapters "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/bulkengine/adapters"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Closing an account ends its sessions, delegated access and temporary access
// for good, whoever closes it (TMS-5).
func TestAccountClosure(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)
	accounts := authrepository.NewPostgres(pool, q)
	bulk := bulkadapters.NewUsers(q)
	setStatus := func(u db.User, status string) error {
		_, err := accounts.UpdateUserPlatform(ctx, u.Uuid, nil, nil, &status)
		return err
	}
	for name, closeAccount := range map[string]func(db.User) error{
		"self":  func(u db.User) error { _, err := accounts.DeactivateUser(ctx, u.ID); return err },
		"admin": func(u db.User) error { return setStatus(u, "disabled") },
		"bulk": func(u db.User) error {
			res, err := bulk.ApplyItem(ctx, "disable", u.Uuid.String())
			if err == nil && !res.OK {
				err = errors.New(res.Error)
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			exec := func(sql string, args ...any) {
				t.Helper()
				_, err := pool.Exec(ctx, sql, args...)
				must(err)
			}
			count := func(sql string, args ...any) (n int) {
				t.Helper()
				must(pool.QueryRow(ctx, sql, args...).Scan(&n))
				return n
			}
			suffix := uuid.NewString()[:8]
			client := "mcp_" + suffix
			exec("INSERT INTO mcp_oauth_clients (client_id, client_name, redirect_uris) VALUES ($1, 'T', '{https://example.test/cb}')", client)
			t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM mcp_oauth_clients WHERE client_id = $1", client) })
			var orgs, depts, projects []int64
			for _, key := range []string{"a", "b"} {
				var org int64
				must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Closure') RETURNING id", "closure-"+key+"-"+suffix).Scan(&org))
				t.Cleanup(func() {
					_, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", org)
				})
				d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org, Name: "D", AiEnabled: true})
				must(err)
				p, err := q.CreateWorkProject(ctx, db.CreateWorkProjectParams{OrganizationID: org, OwnerDepartmentID: d.ID, Key: "CL", Name: "P", Privacy: "private"})
				must(err)
				orgs, depts, projects = append(orgs, org), append(depts, d.ID), append(projects, p.ID)
			}
			const tuple = "INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id, starts_at, expires_at) VALUES ($1, $2, $3, $4, 'user', $5, now() + $6::interval, now() + interval '9 days')"
			users := map[string]db.User{}
			for _, who := range []string{"leaver", "other"} {
				u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "closure-" + who + "-" + suffix + "@example.test", PasswordHash: "x", Name: who, Surname: "C", Status: "active"})
				must(err)
				users[who] = u
				t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID) })
				exec("INSERT INTO refresh_tokens (user_id, token_hash, expires_at) VALUES ($1, gen_random_uuid()::text, now() + interval '1 day')", u.ID)
				for i, org := range orgs {
					must(q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: org, UserID: u.ID}))
					exec("INSERT INTO public_api_keys (organization_id, user_id, name, token_hash, key_prefix, scopes) VALUES ($1, $2, 'k', gen_random_uuid()::text, 'p', '{x}')", org, u.ID)
					exec(`WITH g AS (INSERT INTO mcp_oauth_grants (user_id, client_id, organization_id, resource, scopes) VALUES ($1, $2, $3, '/mcp/business', '{mcp:read}') RETURNING id)
						INSERT INTO mcp_oauth_tokens (token_hash, kind, family, grant_id, client_id, resource, scopes, expires_at)
						SELECT gen_random_uuid()::text, k, gen_random_uuid(), g.id, $2, '/mcp/business', '{mcp:read}', now() + interval '1 day' FROM g, unnest(ARRAY['access', 'refresh']) k`, u.ID, client, org)
					// Started in the first organization, still to start in the second.
					starts := []string{"-1 hour", "1 day"}[i]
					exec(tuple, org, "department", depts[i], "manager", u.ID, starts)
					exec(tuple, org, "project", projects[i], "editor", u.ID, starts)
					exec("INSERT INTO work_project_members (organization_id, project_id, user_id, role, starts_at, expires_at) VALUES ($1, $2, $3, 'editor', now() + $4::interval, now() + interval '9 days')", org, projects[i], u.ID, starts)
					exec("INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id) VALUES ($1, 'department', $2, 'viewer', 'user', $3)", org, depts[i], u.ID)
				}
			}
			leaver, other := users["leaver"], users["other"]
			exec("INSERT INTO refresh_tokens (user_id, impersonator_user_id, token_hash, expires_at) VALUES ($1, $2, gen_random_uuid()::text, now() + interval '1 day')", other.ID, leaver.ID)

			// live is what still works: sessions, API keys, MCP tokens, temporary
			// roles, temporary memberships, permanent roles.
			live := func(id int64) []int {
				t.Helper()
				return []int{
					count("SELECT COUNT(*) FROM refresh_tokens WHERE user_id = $1 AND revoked_at IS NULL", id),
					count("SELECT COUNT(*) FROM public_api_keys WHERE user_id = $1 AND revoked_at IS NULL", id),
					count("SELECT COUNT(*) FROM mcp_oauth_tokens t JOIN mcp_oauth_grants g ON g.id = t.grant_id WHERE g.user_id = $1 AND t.revoked_at IS NULL", id),
					count("SELECT COUNT(*) FROM work_relation_tuples WHERE subject_type = 'user' AND subject_id = $1 AND expires_at > now()", id),
					count("SELECT COUNT(*) FROM work_project_members WHERE user_id = $1 AND expires_at > now()", id),
					count("SELECT COUNT(*) FROM work_relation_tuples WHERE subject_type = 'user' AND subject_id = $1 AND expires_at IS NULL", id),
				}
			}
			expect := func(when string, id int64, want ...int) {
				t.Helper()
				if got := live(id); !slices.Equal(got, want) {
					t.Errorf("%s: live = %v, want %v", when, got, want)
				}
			}
			tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
			must(err)
			loader := identity.Loader{UC: authusecase.New(accounts, tokens)}
			load := func(in jwt.AccessInput) error {
				t.Helper()
				raw, _, err := tokens.IssueAccess(in)
				must(err)
				claims, err := tokens.ParseAccess(raw)
				must(err)
				_, err = loader.LoadPrincipal(httptest.NewRequest("GET", "/", nil), claims)
				return err
			}
			access, err := authz.New(pool, q, nil, "test")
			must(err)
			manages := func() bool {
				t.Helper()
				ok, err := access.Check(ctx, orgs[0], authz.User(leaver.ID), authz.CanManage, authz.Object{Type: authz.TypeDepartment, ID: depts[0]})
				must(err)
				return ok
			}
			impersonated := jwt.AccessInput{UserID: other.Uuid, ImpersonatorID: &leaver.Uuid}

			// Another change of the user ends nothing.
			renamed := "Yeni"
			_, err = accounts.UpdateUserPlatform(ctx, leaver.Uuid, &renamed, nil, nil)
			must(err)
			expect("renamed", leaver.ID, 1, 2, 4, 4, 2, 2)
			expect("before", other.ID, 2, 2, 4, 4, 2, 2)
			must(load(impersonated))
			if !manages() {
				t.Fatal("the temporary manager has no access before the closure")
			}

			must(closeAccount(leaver))
			expect("closed", leaver.ID, 0, 0, 0, 0, 0, 2)
			expect("somebody else", other.ID, 1, 2, 4, 4, 2, 2) // without the impersonated session
			if manages() {
				t.Error("temporary access survived the closure")
			}
			for what, in := range map[string]jwt.AccessInput{"own": {UserID: leaver.Uuid}, "impersonated": impersonated} {
				if err := load(in); !errors.Is(err, authusecase.ErrUserDisabled) {
					t.Errorf("%s access token = %v", what, err)
				}
			}
			must(load(jwt.AccessInput{UserID: other.Uuid}))
			if u, err := accounts.FindUserByUUID(ctx, leaver.Uuid); err != nil || (u.DeactivatedAt != nil) != (name == "self") {
				t.Errorf("deactivated_at = %v, %v", u.DeactivatedAt, err)
			}

			must(setStatus(leaver, "active"))
			expect("enabled again", leaver.ID, 0, 0, 0, 0, 0, 2)
			if manages() {
				t.Error("temporary access came back")
			}

			// What has ended is left to the expiry job, which reports it (see
			// TestTemporaryAccess). It is not run here: it works on every
			// organization and would disturb tests of other packages.
			if n := count("SELECT COUNT(*) FROM work_relation_tuples WHERE subject_type = 'user' AND subject_id = $1 AND expires_at <= now()", leaver.ID) +
				count("SELECT COUNT(*) FROM work_project_members WHERE user_id = $1 AND expires_at <= now()", leaver.ID); n != 6 {
				t.Errorf("%d ended rows for the expiry job, want 6", n)
			}
		})
	}
}
