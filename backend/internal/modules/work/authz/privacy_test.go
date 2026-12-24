package authz_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
)

const (
	makePrivate = "INSERT INTO work_private_projects (organization_id, project_id) VALUES ($1, $2)"
	makePublic  = "DELETE FROM work_private_projects WHERE organization_id = $1 AND project_id = $2"
)

// labelsMatch checks that labels give the same answer as Check for every user.
func (f *fixture) labelsMatch(what string) {
	f.t.Helper()
	for _, id := range []int64{101, 102, 103} {
		record, err := f.svc.ObjectLabels(f.ctx, f.orgA, project(id))
		f.must(err)
		for _, u := range f.users {
			own, err := f.svc.SubjectLabels(f.ctx, f.orgA, authz.User(u))
			f.must(err)
			ok, err := f.svc.Check(f.ctx, f.orgA, authz.User(u), authz.CanView, project(id))
			f.must(err)
			shared := slices.ContainsFunc(own, func(l string) bool { return slices.Contains(record, l) })
			if shared != ok {
				f.t.Errorf("%s: user %d project %d: labels %v and %v, Check = %v", what, u, id, own, record, ok)
			}
		}
	}
}

// A private project is closed to its department manager, the organization
// manager and members of a team with a role; people named on it keep their role.
func TestPrivateProject(t *testing.T) {
	f := setup(t)
	deptManager, orgManager, member := f.users[0], f.users[1], f.users[2]
	ops, team := f.department(f.orgA, "Operasyon"), f.team(f.orgA, "Ekip")
	f.must(f.q.UpsertTeamMember(f.ctx, db.UpsertTeamMemberParams{OrganizationID: f.orgA, TeamID: team, UserID: orgManager, Role: "member"}))
	role := func(typ string, id int64, relation string, s authz.Subject) authz.Tuple {
		return authz.Tuple{Object: authz.Object{Type: typ, ID: id}, Relation: relation, Subject: s}
	}
	owner := authz.Subject{Type: authz.TypeDepartment, ID: ops}
	f.must(f.write(f.orgA, []authz.Tuple{
		role(authz.TypeDepartment, ops, authz.Manager, authz.User(deptManager)),
		role(authz.TypeOrganization, f.orgA, authz.Manager, authz.User(orgManager)),
		role(authz.TypeProject, 101, authz.Parent, owner),
		role(authz.TypeProject, 102, authz.Parent, owner),
		role(authz.TypeProject, 101, authz.Editor, members(authz.TypeTeam, team)),
		role(authz.TypeProject, 101, authz.Editor, authz.User(member)),
	}, nil))
	open := func(what string) {
		t.Helper()
		f.sees(what, f.orgA, deptManager, 101, 102)
		f.sees(what, f.orgA, orgManager, 101, 102)
		f.sees(what, f.orgA, member, 101)
		f.labelsMatch(what)
	}
	open("before")

	// The same project id in another organization is another project.
	f.exec(makePrivate, f.orgB, 101)
	open("private elsewhere")

	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	_, err = tx.Exec(f.ctx, makePrivate, f.orgA, 101)
	f.must(err)
	f.must(tx.Rollback(f.ctx))
	open("rolled back")

	f.exec(makePrivate, f.orgA, 101)
	f.sees("department manager", f.orgA, deptManager, 102)
	f.sees("organization manager in a team with a role", f.orgA, orgManager, 102)
	f.sees("named member", f.orgA, member, 101)
	for _, c := range []struct {
		user     int64
		relation string
		want     bool
	}{
		{deptManager, authz.CanView, false}, {deptManager, authz.CanEdit, false}, {deptManager, authz.CanManage, false},
		{orgManager, authz.CanView, false}, {orgManager, authz.CanEdit, false}, {orgManager, authz.CanManage, false},
		{member, authz.CanView, true}, {member, authz.CanEdit, true}, {member, authz.CanManage, false},
	} {
		ok, err := f.svc.Check(f.ctx, f.orgA, authz.User(c.user), c.relation, project(101))
		if err != nil || ok != c.want {
			t.Errorf("private: user %d %s = %v, %v; want %v", c.user, c.relation, ok, err, c.want)
		}
	}
	f.labelsMatch("private")
	labels, err := f.svc.ObjectLabels(f.ctx, f.orgA, project(101))
	if err != nil || len(labels) != 1 || !strings.HasPrefix(labels[0], "user:") {
		t.Errorf("labels of a private project = %v, %v", labels, err)
	}

	// The paused team role comes back later, so joining the team still needs
	// can_manage on the project, which the organization manager lost.
	join := func() error {
		ctx := orgctx.WithScope(f.ctx, orgctx.Scope{ID: f.orgA, MemberRoles: []string{orgctx.RoleMember}, Permissions: []string{rbac.PermTenantWorkAccess}})
		ctx = authctx.WithPrincipal(ctx, authctx.Principal{UserInternal: orgManager})
		return authz.MayAddMembers(ctx, f.q, f.orgA, authz.Object{Type: authz.TypeTeam, ID: team})
	}
	if err := join(); !errors.Is(err, authz.ErrMembersForbidden) {
		t.Errorf("joining a team with a paused role = %v", err)
	}

	f.exec(makePublic, f.orgA, 101)
	open("no longer private")
	f.must(join())
}

// The projects table (TMS-20) drives the privacy with this trigger function.
func TestSyncProjectPrivacy(t *testing.T) {
	f := setup(t)
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer func() { _ = tx.Rollback(f.ctx) }()
	for _, step := range []struct {
		sql     string
		private int64
	}{
		{"CREATE TEMP TABLE p (organization_id BIGINT, id BIGINT, privacy TEXT) ON COMMIT DROP", 0},
		{"CREATE TRIGGER t AFTER INSERT OR DELETE OR UPDATE OF privacy ON p FOR EACH ROW EXECUTE FUNCTION sync_work_project_privacy()", 0},
		{"INSERT INTO p SELECT id, 1, 'internal' FROM organizations WHERE id = $1", 0},
		{"INSERT INTO p SELECT id, 2, 'private' FROM organizations WHERE id = $1", 1},
		{"UPDATE p SET privacy = 'private' WHERE organization_id = $1", 2},
		{"UPDATE p SET privacy = 'restricted' WHERE organization_id = $1 AND id = 1", 1},
		{"DELETE FROM p WHERE organization_id = $1", 0},
	} {
		args := []any{}
		if strings.Contains(step.sql, "$1") {
			args = append(args, f.orgA)
		}
		if _, err := tx.Exec(f.ctx, step.sql, args...); err != nil {
			t.Fatalf("%s: %v", step.sql, err)
		}
		var n int64
		f.must(tx.QueryRow(f.ctx, "SELECT count(*) FROM work_private_projects WHERE organization_id = $1", f.orgA).Scan(&n))
		if n != step.private {
			t.Errorf("%s: %d private projects, want %d", step.sql, n, step.private)
		}
	}
}
