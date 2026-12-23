package authztemp_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authztemp"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestTemporaryAuthorizer covers project roles, organization isolation and
// members who leave the organization.
func TestTemporaryAuthorizer(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	q := db.New(pool)
	suffix := uuid.NewString()[:8]
	users := map[string]db.User{}
	for _, name := range []string{"owner", "member"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "authz-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name] = u
	}
	orgs := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	org := func(name string) (uuid.UUID, int64) {
		t.Helper()
		o, err := orgs.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Authz " + name + suffix, OwnerUserID: users["owner"].ID})
		if err != nil {
			t.Fatal(err)
		}
		return o.UUID, o.ID
	}
	orgUUID, orgA := org("a")
	_, orgB := org("b")
	user := users["member"].ID
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = ANY($1)", []int64{orgA, orgB})
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = ANY($1)", []int64{user, users["owner"].ID})
	})
	if _, err := orgs.AddMember(ctx, orgUUID, users["member"].Uuid, "agent"); err != nil {
		t.Fatal(err)
	}
	dept, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgA, Name: "Yazılım", AiEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	project := func(key string) int64 {
		t.Helper()
		p, err := q.CreateWorkProject(ctx, db.CreateWorkProjectParams{OrganizationID: orgA, OwnerDepartmentID: dept.ID, Key: key, Name: key, Privacy: "internal"})
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	mine, other := project("MINE"), project("OTHER")
	a := authztemp.New(q)
	check := func(org int64, relation string, o authz.Object, want bool) {
		t.Helper()
		got, err := a.Check(ctx, org, authz.User(user), relation, o)
		if err != nil || got != want {
			t.Fatalf("Check(org %d, %s, %v) = %v, %v; want %v", org, relation, o, got, err, want)
		}
	}
	on := func(id int64) authz.Object { return authz.Object{Type: authz.TypeProject, ID: id} }

	for role, want := range map[string][3]bool{
		authz.Viewer: {true, false, false}, authz.Editor: {true, true, false}, authz.Manager: {true, true, true},
	} {
		if err := q.SetWorkProjectMember(ctx, db.SetWorkProjectMemberParams{OrganizationID: orgA, ProjectID: mine, UserID: user, Role: role}); err != nil {
			t.Fatal(err)
		}
		for i, relation := range []string{authz.CanView, authz.CanEdit, authz.CanManage} {
			check(orgA, relation, on(mine), want[i])
			check(orgB, relation, on(mine), false)
			check(orgA, relation, on(other), false)
			ids, err := a.ListObjects(ctx, orgA, authz.User(user), relation, authz.TypeProject)
			if err != nil || slices.Contains(ids, mine) != want[i] || slices.Contains(ids, other) {
				t.Fatalf("ListObjects(%s) as %s = %v, %v", relation, role, ids, err)
			}
		}
	}
	if _, err := a.Check(ctx, orgA, authz.User(user), "unknown", on(mine)); !errors.Is(err, authz.ErrInvalid) {
		t.Fatalf("unknown relation: %v", err)
	}
	team := authz.Subject{Type: authz.TypeTeam, ID: user, Relation: authz.Member}
	if _, err := a.Check(ctx, orgA, team, authz.CanView, on(mine)); !errors.Is(err, authz.ErrInvalid) {
		t.Fatalf("team subject: %v", err)
	}
	check(orgA, authz.CanView, authz.Object{Type: "unknown", ID: mine}, false)

	d := authz.Object{Type: authz.TypeDepartment, ID: dept.ID}
	check(orgA, authz.CanManage, d, false)
	base := ctx
	ctx = authctx.WithPrincipal(base, authctx.Principal{UserInternal: user})
	ctx = orgctx.WithScope(ctx, orgctx.Scope{ID: orgA, Permissions: []string{rbac.PermTenantWorkAdmin}})
	check(orgA, authz.CanManage, d, true)
	check(orgB, authz.CanManage, d, false)
	ctx = base

	if _, err := pool.Exec(ctx, "DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", orgA, user); err != nil {
		t.Fatal(err)
	}
	check(orgA, authz.CanView, on(mine), false)
}
