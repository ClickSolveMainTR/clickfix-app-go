package work_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	authrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/auth/repository"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The only manager of a project with other members cannot leave, be removed or
// close the account before somebody else manages it.
func TestDeparture(t *testing.T) {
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	suffix := uuid.NewString()[:8]
	users := map[string]db.User{}
	for _, name := range []string{"owner", "lead", "second"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "leave-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "L", Status: "active"})
		must(err)
		users[name] = u
		t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID) })
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	org, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Leave " + suffix, OwnerUserID: users["owner"].ID})
	must(err)
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", org.ID) })
	enabled := map[int64]bool{org.ID: true}
	guard := usecase.New(stubEntitlements{enabled: enabled})
	orgSvc.SetDepartureGuard(guard)
	accounts := authrepository.NewPostgres(pool, q)
	accounts.SetDepartureGuard(guard)

	join := func(name string) {
		t.Helper()
		_, err := orgSvc.AddMember(ctx, org.UUID, users[name].Uuid, "agent")
		must(err)
	}
	join("lead")
	join("second")
	d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org.ID, Name: "Yazılım", AiEnabled: true})
	must(err)
	p, err := q.CreateWorkProject(ctx, db.CreateWorkProjectParams{OrganizationID: org.ID, OwnerDepartmentID: d.ID, Key: "LV", Name: "Leave", Privacy: "private"})
	must(err)
	role := func(name, role string) {
		t.Helper()
		must(q.SetWorkProjectMember(ctx, db.SetWorkProjectMemberParams{OrganizationID: org.ID, ProjectID: p.ID, UserID: users[name].ID, Role: role}))
	}
	exec := func(sql string, id int64) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, id)
		must(err)
	}
	leave := func() error {
		return orgSvc.LeaveOrganization(ctx, orgctx.Scope{ID: org.ID, UUID: org.UUID}, users["lead"].ID)
	}
	left := func(what string) {
		t.Helper()
		if err := leave(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		join("lead")
		role("lead", "manager")
	}

	role("lead", "manager")
	left("nobody else on the project")

	role("second", "editor")
	ownerScope := orgctx.Scope{ID: org.ID, UUID: org.UUID, MemberRole: orgctx.RoleOwner, MemberRoles: []string{orgctx.RoleOwner}}
	_, closing := accounts.DeactivateUser(ctx, users["lead"].ID)
	for what, err := range map[string]error{
		"leave":           leave(),
		"removed":         orgSvc.RemoveTenantMember(ctx, ownerScope, users["lead"].Uuid),
		"platform remove": orgSvc.RemoveMember(ctx, org.UUID, users["lead"].Uuid),
		"close account":   closing,
	} {
		if !errors.Is(err, model.ErrManagerRequired) {
			t.Errorf("%s = %v", what, err)
		}
	}
	if u, err := q.GetUserByID(ctx, users["lead"].ID); err != nil || u.Status != "active" {
		t.Fatalf("refused, but the account is %q, %v", u.Status, err)
	}

	// Somebody who is not the manager may go.
	must(orgSvc.RemoveMember(ctx, org.UUID, users["second"].Uuid))
	join("second")

	// Another manager is enough, unless their account is closed.
	role("second", "manager")
	left("another manager")

	// Temporary managers do not count (TMS-12), and expired members are gone.
	window := func(name, from, to string) {
		t.Helper()
		exec("UPDATE work_project_members SET starts_at = now() + interval '"+from+"', expires_at = now() + interval '"+to+"' WHERE user_id = $1", users[name].ID)
	}
	window("second", "0", "1 day")
	if err := leave(); !errors.Is(err, model.ErrManagerRequired) {
		t.Errorf("the other manager is temporary = %v", err)
	}
	window("second", "-2 days", "-1 day")
	left("the only other member has expired")
	role("second", "editor")
	window("lead", "0", "1 day")
	left("the manager is temporary")
	role("second", "manager")
	role("owner", "viewer")
	exec("UPDATE users SET status = 'disabled' WHERE id = $1", users["second"].ID)
	if err := leave(); !errors.Is(err, model.ErrManagerRequired) {
		t.Errorf("the other manager is disabled = %v", err)
	}

	// Nobody can choose a manager with the module off or in an archived project.
	enabled[org.ID] = false
	left("module off")
	enabled[org.ID] = true
	exec("UPDATE work_projects SET archived_at = now() WHERE id = $1", p.ID)
	left("archived")
}
