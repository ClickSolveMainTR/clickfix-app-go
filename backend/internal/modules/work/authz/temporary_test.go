package authz_test

import (
	"errors"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/jackc/pgx/v5"
)

func (f *fixture) grant(t authz.Tuple, w authz.Window) (bool, error) {
	var given bool
	err := pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		var err error
		given, err = f.svc.Grant(f.ctx, f.q.WithTx(tx), f.orgA, t, w)
		return err
	})
	return given, err
}

// window is relative to the database clock.
func (f *fixture) window(start, end time.Duration) authz.Window {
	f.t.Helper()
	now, err := f.q.WorkNow(f.ctx)
	f.must(err)
	return authz.Window{StartsAt: now.Time.Add(start), ExpiresAt: now.Time.Add(end)}
}

// The cache is on in this fixture: the answers must change by time alone.
func TestTemporaryAccessStartsAndEndsOnTime(t *testing.T) {
	f := setup(t)
	member, direct := f.users[0], f.users[1]
	team, dept := f.team(f.orgA, "Ekip"), f.department(f.orgA, "Departman")
	f.exec("INSERT INTO team_members (organization_id, team_id, user_id, role) VALUES ($1, $2, $3, 'member')", f.orgA, team, member)
	f.must(f.write(f.orgA, []authz.Tuple{{Object: project(103), Relation: authz.Parent, Subject: authz.Subject{Type: authz.TypeDepartment, ID: dept}}}, nil))

	for tuple, w := range map[authz.Tuple]authz.Window{
		viewer(101, members(authz.TypeTeam, team)): f.window(0, 2*time.Second),
		viewer(102, authz.User(direct)):            f.window(2*time.Second, time.Hour),
		{Object: authz.Object{Type: authz.TypeDepartment, ID: dept}, Relation: authz.Manager, Subject: authz.User(direct)}: f.window(0, 2*time.Second),
	} {
		if given, err := f.grant(tuple, w); err != nil || !given {
			t.Fatalf("grant %+v = %v, %v", tuple, given, err)
		}
	}
	// The expiry job is platform-wide, and tests of other packages run it on this
	// database at the same time. It skips locked rows,
	// and these are gone before the lock is.
	lock, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer func() {
		_, _ = lock.Exec(f.ctx, "DELETE FROM work_relation_tuples WHERE organization_id = $1", f.orgA)
		_ = lock.Commit(f.ctx)
	}()
	_, err = lock.Exec(f.ctx, "SELECT id FROM work_relation_tuples WHERE organization_id = $1 FOR UPDATE", f.orgA)
	f.must(err)
	before, err := f.q.WorkAuthzVersion(f.ctx, f.orgA)
	f.must(err)
	f.sees("through the team, in time", f.orgA, member, 101)
	f.sees("through the department, in time", f.orgA, direct, 103)
	labels, err := f.svc.ObjectLabels(f.ctx, f.orgA, project(102))
	if err != nil || len(labels) != 1 {
		t.Errorf("labels before the start = %v, %v", labels, err)
	}

	time.Sleep(2200 * time.Millisecond)
	f.sees("the team role ended", f.orgA, member)
	f.sees("one ended, one started", f.orgA, direct, 102)
	after, err := f.q.WorkAuthzVersion(f.ctx, f.orgA)
	f.must(err)
	if after.Version != before.Version || after.Boundary <= before.Boundary {
		t.Errorf("version %+v -> %+v; only time should have moved", before, after)
	}
	if labels, err := f.svc.ObjectLabels(f.ctx, f.orgA, project(101)); err != nil || len(labels) != 0 {
		t.Errorf("labels after the end = %v, %v", labels, err)
	}
	f.sees("the other organization", f.orgB, direct)
}

func TestCheckUntil(t *testing.T) {
	f := setup(t)
	u := f.users[0]
	w := f.window(0, time.Hour)
	f.must(f.write(f.orgA, []authz.Tuple{viewer(101, authz.User(u))}, nil))
	_, err := f.grant(viewer(102, authz.User(u)), w)
	f.must(err)
	_, err = f.grant(viewer(103, authz.User(u)), f.window(time.Minute, 2*time.Hour))
	f.must(err)
	for _, c := range []struct {
		what  string
		id    int64
		until time.Time
		want  bool
	}{
		{"permanent, for good", 101, time.Time{}, true},
		{"permanent, for a while", 101, w.ExpiresAt, true},
		{"temporary, for good", 102, time.Time{}, false},
		{"temporary, to its end", 102, w.ExpiresAt, true},
		{"temporary, past its end", 102, w.ExpiresAt.Add(time.Microsecond), false},
		{"not started", 103, w.ExpiresAt, false},
	} {
		ok, err := f.svc.CheckUntil(f.ctx, f.orgA, authz.User(u), authz.CanView, project(c.id), c.until)
		if err != nil || ok != c.want {
			t.Errorf("%s = %v, %v; want %v", c.what, ok, err, c.want)
		}
	}
	if _, err := f.svc.CheckUntil(f.ctx, f.orgA, authz.User(u), authz.Viewer, project(101), time.Time{}); !errors.Is(err, authz.ErrInvalid) {
		t.Errorf("stored relation = %v, want ErrInvalid", err)
	}
}

func TestGrantOverExistingRoles(t *testing.T) {
	f := setup(t)
	u := f.users[0]
	role := viewer(101, authz.User(u))
	step := func(what string, w authz.Window, want bool) {
		t.Helper()
		if given, err := f.grant(role, w); err != nil || given != want {
			t.Fatalf("%s = %v, %v; want %v", what, given, err, want)
		}
	}
	step("temporary", f.window(0, time.Hour), true)
	step("extended", f.window(0, 2*time.Hour), true)
	f.exec("UPDATE work_relation_tuples SET starts_at = now() - interval '2 hours', expires_at = now() - interval '1 hour' WHERE organization_id = $1", f.orgA)
	f.sees("expired", f.orgA, u)
	step("again before the cleanup", f.window(0, time.Hour), true)
	f.sees("given again", f.orgA, u, 101)
	step("made permanent", authz.Window{}, true)
	step("temporary over permanent", f.window(0, time.Hour), false)
	if ok, err := f.svc.CheckUntil(f.ctx, f.orgA, authz.User(u), authz.CanView, project(101), time.Time{}); err != nil || !ok {
		t.Errorf("still permanent = %v, %v", ok, err)
	}

	owner := authz.Tuple{Object: project(101), Relation: authz.Parent, Subject: authz.Subject{Type: authz.TypeDepartment, ID: f.department(f.orgA, "D")}}
	if _, err := f.grant(owner, f.window(0, time.Hour)); !errors.Is(err, authz.ErrInvalid) {
		t.Errorf("temporary parent = %v, want ErrInvalid", err)
	}
	if _, err := f.grant(viewer(102, authz.User(u)), f.window(0, 31*24*time.Hour)); err == nil {
		t.Error("the database took 31 days")
	}
}

// Expired roles of a team do not count any more, those to come do.
func TestTemporaryTeamRolesCarryAccess(t *testing.T) {
	f := setup(t)
	team := f.team(f.orgA, "Ekip")
	ask := func() (int, bool) {
		t.Helper()
		rows, err := f.q.WorkMemberRoleObjects(f.ctx, db.WorkMemberRoleObjectsParams{OrganizationID: f.orgA, TeamID: team})
		f.must(err)
		carries, err := f.q.WorkBranchCarriesAccess(f.ctx, db.WorkBranchCarriesAccessParams{OrganizationID: f.orgA, TeamID: team})
		f.must(err)
		return len(rows), carries
	}
	_, err := f.grant(viewer(101, members(authz.TypeTeam, team)), f.window(time.Hour, 2*time.Hour))
	f.must(err)
	if n, carries := ask(); n != 1 || !carries {
		t.Errorf("to come: %d, %v", n, carries)
	}
	f.exec("UPDATE work_relation_tuples SET starts_at = now() - interval '2 hours', expires_at = now() WHERE organization_id = $1", f.orgA)
	if n, carries := ask(); n != 0 || carries {
		t.Errorf("expired: %d, %v", n, carries)
	}
}

// A membership has no end, so only a permanent manager puts people into a team
// whose members have a role, or moves it.
func TestTemporaryManagerAddsNoMembers(t *testing.T) {
	f := setup(t)
	u, team := f.users[0], f.team(f.orgA, "Ekip")
	manager := authz.Tuple{Object: authz.Object{Type: authz.TypeOrganization, ID: f.orgA}, Relation: authz.Manager, Subject: authz.User(u)}
	onTeam := authz.Tuple{Object: authz.Object{Type: authz.TypeTeam, ID: team}, Relation: authz.Viewer, Subject: members(authz.TypeTeam, team)}
	f.must(f.write(f.orgA, []authz.Tuple{onTeam}, nil))
	_, err := f.grant(manager, f.window(0, time.Hour))
	f.must(err)
	ctx := orgctx.WithScope(f.ctx, orgctx.Scope{ID: f.orgA, MemberRoles: []string{orgctx.RoleMember}, Permissions: []string{rbac.PermTenantWorkAccess}})
	ctx = authctx.WithPrincipal(ctx, authctx.Principal{UserInternal: u})
	ask := func(what string, want error) {
		t.Helper()
		if err := authz.MayAddMembers(ctx, f.q, f.orgA, authz.Object{Type: authz.TypeTeam, ID: team}); !errors.Is(err, want) {
			t.Errorf("%s: add = %v, want %v", what, err, want)
		}
		if err := authz.MayMoveTeam(ctx, f.q, f.orgA, team); !errors.Is(err, want) {
			t.Errorf("%s: move = %v, want %v", what, err, want)
		}
	}
	ask("temporary", authz.ErrMembersForbidden)
	_, err = f.grant(manager, authz.Window{})
	f.must(err)
	ask("permanent", nil)
}
