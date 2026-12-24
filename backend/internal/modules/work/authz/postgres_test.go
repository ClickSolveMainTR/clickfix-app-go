package authz_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type fixture struct {
	t          *testing.T
	ctx        context.Context
	pool       *pgxpool.Pool
	q          *db.Queries
	svc        *authz.Service
	orgA, orgB int64
	users      []int64 // members of both organizations
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	f := &fixture{t: t, ctx: context.Background()}
	var err error
	if f.pool, err = pgxpool.New(f.ctx, dsn); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.pool.Close)
	f.q = db.New(f.pool)
	rdb := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	if f.svc, err = authz.New(f.pool, f.q, rdb, "test"); err != nil {
		t.Fatal(err)
	}
	suffix := uuid.NewString()[:8]
	for i, org := range []*int64{&f.orgA, &f.orgB} {
		f.scan(org, "INSERT INTO organizations (slug, name) VALUES ($1, 'Authz') RETURNING id", []string{"authz-a-", "authz-b-"}[i]+suffix)
	}
	for _, name := range []string{"u1", "u2", "u3"} {
		u, err := f.q.CreateUser(f.ctx, db.CreateUserParams{Email: "authz-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "A", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		f.users = append(f.users, u.ID)
		f.join(f.orgA, u.ID)
		f.join(f.orgB, u.ID)
	}
	t.Cleanup(func() {
		_, _ = f.pool.Exec(f.ctx, "DELETE FROM organizations WHERE id = ANY($1)", []int64{f.orgA, f.orgB})
		_, _ = f.pool.Exec(f.ctx, "DELETE FROM users WHERE id = ANY($1)", f.users)
	})
	return f
}

func (f *fixture) scan(dst *int64, sql string, args ...any) {
	f.t.Helper()
	if err := f.pool.QueryRow(f.ctx, sql, args...).Scan(dst); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) join(org, user int64) {
	f.t.Helper()
	f.must(f.q.SCIMMember(f.ctx, db.SCIMMemberParams{OrganizationID: org, UserID: user}))
}

func (f *fixture) team(org int64, name string) int64 {
	f.t.Helper()
	id, err := f.q.SCIMCreateTeam(f.ctx, db.SCIMCreateTeamParams{OrganizationID: org, Name: name})
	f.must(err)
	return id
}

func (f *fixture) department(org int64, name string) int64 {
	f.t.Helper()
	d, err := f.q.CreateDepartment(f.ctx, db.CreateDepartmentParams{OrganizationID: org, Name: name, AiEnabled: true})
	f.must(err)
	return d.ID
}

func (f *fixture) write(org int64, add, remove []authz.Tuple) error {
	return pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		return f.svc.Write(f.ctx, f.q.WithTx(tx), org, add, remove)
	})
}

// sees checks the projects a user can view, with Check and ListObjects.
func (f *fixture) sees(what string, org, user int64, want ...int64) {
	f.t.Helper()
	got, err := f.svc.ListObjects(f.ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil || !slices.Equal(got, want) {
		f.t.Errorf("%s: sees %v, %v; want %v", what, got, err, want)
	}
	for _, id := range []int64{101, 102, 103} {
		ok, err := f.svc.Check(f.ctx, org, authz.User(user), authz.CanView, project(id))
		if err != nil || ok != slices.Contains(want, id) {
			f.t.Errorf("%s: Check(%d) = %v, %v", what, id, ok, err)
		}
	}
}

func project(id int64) authz.Object { return authz.Object{Type: authz.TypeProject, ID: id} }

func viewer(id int64, s authz.Subject) authz.Tuple {
	return authz.Tuple{Object: project(id), Relation: authz.Viewer, Subject: s}
}

func members(typ string, id int64) authz.Subject {
	return authz.Subject{Type: typ, ID: id, Relation: authz.Member}
}

func TestWriteInvalidatesAndIsolates(t *testing.T) {
	f := setup(t)
	u := f.users[0]
	f.sees("nothing granted", f.orgA, u)
	for range 2 { // the second write changes nothing
		f.must(f.write(f.orgA, []authz.Tuple{viewer(101, authz.User(u)), viewer(102, authz.User(u))}, nil))
	}
	f.sees("granted", f.orgA, u, 101, 102)
	f.sees("another user", f.orgA, f.users[1])
	f.sees("another organization", f.orgB, u)

	// Removing in the other organization does not reach this one.
	f.must(f.write(f.orgB, nil, []authz.Tuple{viewer(101, authz.User(u))}))
	f.sees("removed elsewhere", f.orgA, u, 101, 102)
	f.must(f.write(f.orgA, nil, []authz.Tuple{viewer(101, authz.User(u))}))
	f.sees("removed", f.orgA, u, 102)

	// The change exists for others only once the transaction commits.
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	f.must(f.svc.Write(f.ctx, f.q.WithTx(tx), f.orgA, []authz.Tuple{viewer(103, authz.User(u))}, nil))
	f.sees("before commit", f.orgA, u, 102)
	f.must(tx.Rollback(f.ctx))
	f.sees("rolled back", f.orgA, u, 102)

	f.must(pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		return f.svc.DeleteObject(f.ctx, f.q.WithTx(tx), f.orgA, project(102))
	}))
	f.sees("project deleted", f.orgA, u)
}

func TestWriteRefuses(t *testing.T) {
	f := setup(t)
	u := authz.User(f.users[0])
	var outsider int64
	f.scan(&outsider, "INSERT INTO users (email, password_hash, name, surname, status) VALUES ($1, 'x', 'Out', 'Sider', 'active') RETURNING id", "authz-out-"+uuid.NewString()[:8]+"@example.test")
	f.users = append(f.users, outsider)
	foreignTeam, foreignDepartment := f.team(f.orgB, "Yabancı"), f.department(f.orgB, "Yabancı")
	ownTeam := f.team(f.orgA, "Ekip")
	for name, bad := range map[string]authz.Tuple{
		"user of another organization":       viewer(101, authz.User(outsider)),
		"team of another organization":       viewer(101, members(authz.TypeTeam, foreignTeam)),
		"department of another organization": viewer(101, members(authz.TypeDepartment, foreignDepartment)),
		"manager of a foreign department":    {Object: authz.Object{Type: authz.TypeDepartment, ID: foreignDepartment}, Relation: authz.Manager, Subject: u},
		"another organization":               {Object: authz.Object{Type: authz.TypeOrganization, ID: f.orgB}, Relation: authz.Viewer, Subject: u},
		"parent of a department":             {Object: authz.Object{Type: authz.TypeDepartment, ID: f.department(f.orgA, "Bölüm")}, Relation: authz.Parent, Subject: authz.Subject{Type: authz.TypeOrganization, ID: f.orgA}},
		"team membership":                    {Object: authz.Object{Type: authz.TypeTeam, ID: ownTeam}, Relation: authz.Member, Subject: u},
		"asked relation":                     {Object: project(101), Relation: authz.CanView, Subject: u},
		"team itself, not its members":       viewer(101, authz.Subject{Type: authz.TypeTeam, ID: ownTeam}),
		"no project id":                      viewer(0, u),
	} {
		if err := f.write(f.orgA, []authz.Tuple{viewer(102, u), bad}, nil); !errors.Is(err, authz.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	f.sees("nothing was stored", f.orgA, f.users[0])
}

// Memberships change outside this package (SCIM here); the cache follows.
func TestMembershipChangesInvalidate(t *testing.T) {
	f := setup(t)
	u1, u2, u3 := f.users[0], f.users[1], f.users[2]
	support, sales := f.team(f.orgA, "Destek"), f.team(f.orgA, "Satış")
	dept := f.department(f.orgA, "Operasyon")
	f.must(f.write(f.orgA, []authz.Tuple{
		viewer(101, members(authz.TypeTeam, support)),
		viewer(102, members(authz.TypeDepartment, dept)),
	}, nil))
	f.sees("not in a team yet", f.orgA, u1)

	f.must(f.q.UpsertTeamMember(f.ctx, db.UpsertTeamMemberParams{OrganizationID: f.orgA, TeamID: support, UserID: u1, Role: "lead"}))
	f.must(f.q.UpsertTeamMember(f.ctx, db.UpsertTeamMemberParams{OrganizationID: f.orgA, TeamID: sales, UserID: u2, Role: "member"}))
	f.sees("joined the team", f.orgA, u1, 101)
	f.exec("UPDATE teams SET department_id = $1 WHERE id = $2", dept, support)
	f.sees("the team moved into the department", f.orgA, u1, 101, 102)
	f.sees("a team outside", f.orgA, u2)

	_, err := f.q.AddDepartmentMember(f.ctx, db.AddDepartmentMemberParams{OrganizationID: f.orgA, DepartmentID: dept, UserID: u3})
	f.must(err)
	f.sees("direct department member", f.orgA, u3, 102)
	_, err = f.q.RemoveDepartmentMember(f.ctx, db.RemoveDepartmentMemberParams{OrganizationID: f.orgA, DepartmentID: dept, UserID: u3})
	f.must(err)
	f.sees("left the department", f.orgA, u3)

	f.must(f.q.SCIMClearMembers(f.ctx, db.SCIMClearMembersParams{OrganizationID: f.orgA, TeamID: support}))
	f.sees("SCIM emptied the team", f.orgA, u1)
}

func TestDeletedRecordsLoseTheirTuples(t *testing.T) {
	f := setup(t)
	u := f.users[0]
	team, dept := f.team(f.orgA, "Destek"), f.department(f.orgA, "Operasyon")
	f.must(f.q.UpsertTeamMember(f.ctx, db.UpsertTeamMemberParams{OrganizationID: f.orgA, TeamID: team, UserID: u, Role: "member"}))
	f.must(f.write(f.orgA, []authz.Tuple{
		viewer(101, authz.User(u)),
		viewer(102, members(authz.TypeTeam, team)),
		viewer(103, members(authz.TypeDepartment, dept)),
		{Object: authz.Object{Type: authz.TypeDepartment, ID: dept}, Relation: authz.Manager, Subject: authz.User(u)},
	}, nil))
	f.must(f.write(f.orgB, []authz.Tuple{viewer(101, authz.User(u))}, nil))
	f.sees("before", f.orgA, u, 101, 102)
	left := func(what string, want int64) {
		t.Helper()
		var n int64
		f.scan(&n, "SELECT count(*) FROM work_relation_tuples WHERE organization_id = $1", f.orgA)
		if n != want {
			t.Errorf("%s: %d tuples left, want %d", what, n, want)
		}
	}
	f.must(f.q.SCIMDeleteGroup(f.ctx, db.SCIMDeleteGroupParams{OrganizationID: f.orgA, ID: team}))
	f.sees("team deleted", f.orgA, u, 101)
	left("team deleted", 3)
	f.exec("DELETE FROM departments WHERE id = $1", dept)
	left("department deleted", 1)

	f.exec("DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", f.orgA, u)
	f.sees("left the organization", f.orgA, u)
	f.join(f.orgA, u)
	f.sees("came back", f.orgA, u)
	f.sees("still in the other organization", f.orgB, u, 101)

	f.must(f.write(f.orgA, []authz.Tuple{viewer(101, authz.User(u))}, nil))
	f.exec("DELETE FROM organizations WHERE id = $1", f.orgA)
	left("organization deleted", 0)
}

// Someone who leaves while a tuple is being written must not keep it.
func TestLeavingDuringWrite(t *testing.T) {
	f := setup(t)
	u := f.users[0]
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer func() { _ = tx.Rollback(f.ctx) }()
	f.must(f.svc.Write(f.ctx, f.q.WithTx(tx), f.orgA, []authz.Tuple{viewer(101, authz.User(u))}, nil))
	done := make(chan error, 1)
	go func() {
		_, err := f.pool.Exec(f.ctx, "DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", f.orgA, u)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("the member left before the write ended: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	f.must(tx.Commit(f.ctx))
	f.must(<-done)
	f.join(f.orgA, u)
	f.sees("came back", f.orgA, u)
}

func TestVersionBumpsOncePerTransaction(t *testing.T) {
	f := setup(t)
	version := func() int64 {
		t.Helper()
		v, err := f.q.WorkAuthzVersion(f.ctx, f.orgA)
		f.must(err)
		return v.Version
	}
	before := version()
	add := []authz.Tuple{}
	for _, u := range f.users {
		add = append(add, viewer(101, authz.User(u)), viewer(102, authz.User(u)))
	}
	f.must(f.write(f.orgA, add, nil))
	if got := version(); got != before+1 {
		t.Errorf("version %d -> %d, want one step", before, got)
	}
	team := f.team(f.orgA, "Ekip")
	after := version()
	f.must(f.q.SCIMRenameTeam(f.ctx, db.SCIMRenameTeamParams{OrganizationID: f.orgA, ID: team, Name: "Yeni ad"}))
	if got := version(); got != after {
		t.Errorf("a rename moved the version %d -> %d", after, got)
	}
	f.must(f.q.SetTeamParent(f.ctx, db.SetTeamParentParams{OrganizationID: f.orgA, ID: team, ParentID: pgtype.Int8{Int64: f.team(f.orgA, "Üst"), Valid: true}}))
	if got := version(); got <= after {
		t.Errorf("a move kept the version at %d", got)
	}
}

// Roles follow the structure tables: new departments, moved teams and a
// project's owner department count from the commit on.
func TestRolesFollowTheStructure(t *testing.T) {
	f := setup(t)
	orgManager, deptManager := f.users[0], f.users[1]
	manages := func(what string, org, user int64, typ string, want ...int64) {
		t.Helper()
		got, err := f.svc.ListObjects(f.ctx, org, authz.User(user), authz.CanManage, typ)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: manages %s %v, %v; want %v", what, typ, got, err, want)
		}
	}
	role := func(typ string, id, user int64) authz.Tuple {
		return authz.Tuple{Object: authz.Object{Type: typ, ID: id}, Relation: authz.Manager, Subject: authz.User(user)}
	}
	owner := func(dept int64) []authz.Tuple {
		return []authz.Tuple{{Object: project(101), Relation: authz.Parent, Subject: authz.Subject{Type: authz.TypeDepartment, ID: dept}}}
	}
	ops := f.department(f.orgA, "Operasyon")
	f.must(f.write(f.orgA, []authz.Tuple{role(authz.TypeOrganization, f.orgA, orgManager), role(authz.TypeDepartment, ops, deptManager)}, nil))
	manages("start", f.orgA, orgManager, authz.TypeDepartment, ops)
	sales := f.department(f.orgA, "Satış")
	manages("a new department", f.orgA, orgManager, authz.TypeDepartment, ops, sales)

	top, sub := f.team(f.orgA, "Ekip"), f.team(f.orgA, "Alt ekip")
	f.must(f.q.SetTeamParent(f.ctx, db.SetTeamParentParams{OrganizationID: f.orgA, ID: sub, ParentID: pgtype.Int8{Int64: top, Valid: true}}))
	manages("teams without a department", f.orgA, orgManager, authz.TypeTeam, top, sub)
	manages("teams without a department", f.orgA, deptManager, authz.TypeTeam)
	f.exec("UPDATE teams SET department_id = $1 WHERE id = ANY($2)", ops, []int64{top, sub})
	manages("the branch moved in", f.orgA, deptManager, authz.TypeTeam, top, sub)

	f.must(f.write(f.orgA, owner(ops), nil))
	f.sees("project of the department", f.orgA, deptManager, 101)
	f.must(f.write(f.orgA, owner(sales), owner(ops)))
	f.sees("project moved away", f.orgA, deptManager)
	f.sees("project moved away", f.orgA, orgManager, 101)

	f.department(f.orgB, "Yabancı")
	manages("another organization", f.orgB, orgManager, authz.TypeDepartment)
	f.exec("DELETE FROM departments WHERE id = $1", ops)
	manages("department deleted", f.orgA, deptManager, authz.TypeTeam)
	manages("department deleted", f.orgA, orgManager, authz.TypeDepartment, sales)
}
