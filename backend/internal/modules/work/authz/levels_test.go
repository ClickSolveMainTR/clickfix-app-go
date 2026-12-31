package authz_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
)

// Internal projects are open to every member for reading. Owners manage every
// project, private ones too, and open projects in every department. The service
// caches in Redis, so each step also proves that the change ended the cached
// answers.
func TestInternalProjectsAndOwners(t *testing.T) {
	f := setup(t)
	owner, member, named := f.users[0], f.users[1], f.users[2]
	ops := f.department(f.orgA, "Operasyon")
	ids := map[string]int64{}
	for key, privacy := range map[string]string{"INT": "internal", "RES": "restricted", "PRI": "private"} {
		var id int64
		f.scan(&id, "INSERT INTO work_projects (organization_id, owner_department_id, key, name, privacy) VALUES ($1, $2, $3, $3, $4) RETURNING id", f.orgA, ops, key, privacy)
		ids[key] = id
	}
	f.must(f.write(f.orgA, []authz.Tuple{viewer(ids["PRI"], authz.User(named))}, nil))
	all := []int64{ids["INT"], ids["RES"], ids["PRI"]}
	want := func(what string, user int64, relation string, keys ...string) {
		t.Helper()
		expected := []int64{}
		for _, k := range keys {
			expected = append(expected, ids[k])
		}
		slices.Sort(expected)
		got, err := f.svc.ListObjects(f.ctx, f.orgA, authz.User(user), relation, authz.TypeProject)
		if err != nil || !slices.Equal(got, expected) {
			t.Errorf("%s: %s = %v, %v; want %v", what, relation, got, err, expected)
		}
		if relation != authz.CanView {
			return
		}
		own, err := f.svc.SubjectLabels(f.ctx, f.orgA, authz.User(user))
		f.must(err)
		for _, id := range all {
			record, err := f.svc.ObjectLabels(f.ctx, f.orgA, project(id))
			f.must(err)
			if shared := slices.ContainsFunc(own, func(l string) bool { return slices.Contains(record, l) }); shared != slices.Contains(expected, id) {
				t.Errorf("%s: project %d labels %v and %v do not match the access", what, id, own, record)
			}
		}
	}
	// opens checks where the user may open projects for good, as Projects.Create asks.
	opens := func(what string, org, user int64, departments ...int64) {
		t.Helper()
		got, err := f.svc.ListObjects(f.ctx, org, authz.User(user), authz.CanCreateProjects, authz.TypeDepartment)
		if err != nil || !slices.Equal(got, departments) {
			t.Errorf("%s: opens projects in %v, %v; want %v", what, got, err, departments)
		}
		for _, d := range departments {
			if ok, err := f.svc.CheckUntil(f.ctx, org, authz.User(user), authz.CanCreateProjects, authz.Object{Type: authz.TypeDepartment, ID: d}, time.Time{}); err != nil || !ok {
				t.Errorf("%s: opens projects in %d for good = %v, %v", what, d, ok, err)
			}
		}
	}
	const role = `INTO organization_member_roles (organization_id, member_id, role_id)
		SELECT m.organization_id, m.id, r.id FROM organization_members m, roles r
		WHERE m.organization_id = $1 AND m.user_id = $2 AND r.slug = 'owner' AND r.scope = 'tenant' AND r.organization_id IS NULL`

	want("before ownership", owner, authz.CanView, "INT")
	opens("before ownership", f.orgA, owner)
	f.exec("INSERT "+role, f.orgA, owner)
	opens("owner", f.orgA, owner, ops)
	later := f.department(f.orgA, "Finans")
	opens("owner, new department", f.orgA, owner, ops, later)
	opens("member", f.orgA, member)
	if got, err := f.svc.ListObjects(f.ctx, f.orgA, authz.User(owner), authz.CanManage, authz.TypeDepartment); err != nil || len(got) != 0 {
		t.Errorf("owner manages departments %v, %v", got, err)
	}
	want("owner", owner, authz.CanView, "INT", "RES", "PRI")
	want("owner", owner, authz.CanManage, "INT", "RES", "PRI")
	want("member", member, authz.CanView, "INT")
	want("member", member, authz.CanEdit)
	want("named member", named, authz.CanView, "INT", "PRI")

	f.exec("UPDATE work_projects SET privacy = 'restricted' WHERE id = $1", ids["INT"])
	want("no longer internal", member, authz.CanView)
	f.exec("UPDATE work_projects SET privacy = 'internal' WHERE id = $1", ids["RES"])
	want("now internal", member, authz.CanView, "RES")

	// Another organization's owner and members get nothing here.
	f.exec("INSERT "+role, f.orgB, member)
	want("owner elsewhere", member, authz.CanView, "RES")
	opens("owner elsewhere", f.orgA, member)
	if got, err := f.svc.ListObjects(f.ctx, f.orgB, authz.User(member), authz.CanView, authz.TypeProject); err != nil || len(got) != 0 {
		t.Errorf("other organization sees %v, %v", got, err)
	}

	f.exec("DELETE FROM organization_member_roles mr USING organization_members m, roles r WHERE m.id = mr.member_id AND r.id = mr.role_id AND r.slug = 'owner' AND m.organization_id = $1 AND m.user_id = $2", f.orgA, owner)
	want("ownership given up", owner, authz.CanView, "RES")
	opens("ownership given up", f.orgA, owner)
	f.exec("DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", f.orgA, member)
	want("left", member, authz.CanView)

	// This access is derived; it cannot be stored.
	err := f.write(f.orgA, []authz.Tuple{viewer(ids["PRI"], members(authz.TypeOrganization, f.orgA))}, nil)
	if !errors.Is(err, authz.ErrInvalid) {
		t.Errorf("storing organization access = %v", err)
	}
}
