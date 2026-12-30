package work_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
)

// explained is the break-glass fixture (a restricted and a private project in
// ops) with the access route and an internal project in sales.
type explained struct{ *glass }

func newExplained(t *testing.T) *explained {
	e := &explained{newGlass(t)}
	scopes, ids := orgResolver{}, userLoader{}
	for _, u := range e.users {
		ids[u.Uuid] = u.ID
	}
	for name, sc := range map[string]orgctx.Scope{"a": e.a, "b": e.b} {
		sc.Permissions = []string{rbac.PermTenantWorkAccess}
		scopes[name+"/member"] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}
		scopes[name+"/admin"] = sc
		sc.Permissions = nil
		scopes[name+"/none"] = sc
	}
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{e.a.ID: true, e.b.ID: true}})
	access := usecase.NewAccess(e.pool, e.q, e.access)
	work.RegisterRoutes(e.mux, svc, access, e.token, ids, scopes)
	work.RegisterAccessRoutes(e.mux, svc, handler.NewAccess(access), e.token, ids, scopes)
	e.as("sales", 201, "POST", "projects", obj{"name": "IN", "key": "IN", "privacy": "internal", "owner_department_uuid": e.sales})
	return e
}

func (e *explained) path(user string) string {
	return "members/" + e.users[user].Uuid.String() + "/access"
}

// why is "KEY level: reason; reason" per project, as the admin or the person
// sees it. It also checks the answer against Check and ListObjects.
func (e *explained) why(viewer, org, user string) []string {
	e.Helper()
	page := e.call(200, viewer, org, "GET", e.path(user), nil)
	out := []string{}
	for _, raw := range page["items"].([]any) {
		item := raw.(obj)
		reasons := []string{}
		for _, r := range item["reasons"].([]any) {
			reasons = append(reasons, reasonText(r.(obj)))
		}
		out = append(out, item["project"].(obj)["key"].(string)+" "+item["level"].(string)+": "+strings.Join(reasons, "; "))
	}
	if page["total"] != float64(len(out)) {
		e.Errorf("total = %v, items = %v", page["total"], out)
	}
	return out
}

func reasonText(r obj) string {
	parts := []string{r["kind"].(string), r["role"].(string)}
	if c, ok := r["custom_role"].(obj); ok {
		parts = append(parts, c["name"].(string))
	}
	if s, ok := r["scope"].(obj); ok {
		parts = append(parts, "on", s["type"].(string), s["name"].(string))
	}
	if s, ok := r["subject"].(obj); ok {
		parts = append(parts, "to", s["type"].(string), s["name"].(string))
	}
	if r["expires_at"] != nil {
		parts = append(parts, "until")
	}
	return strings.Join(parts, " ")
}

func (e *explained) expectWhy(when, viewer, org, user string, want ...string) {
	e.Helper()
	if got := e.why(viewer, org, user); !slices.Equal(got, want) {
		e.Errorf("%s:\n got %q\nwant %q", when, got, want)
	}
	e.agrees(when, user)
}

// agrees compares the explanation with what Check and ListObjects answer.
func (e *explained) agrees(when, user string) {
	e.Helper()
	ctx, id := context.Background(), e.users[user].ID
	why, err := e.access.Explain(ctx, e.a.ID, id)
	e.must(err)
	listed, err := e.access.ListObjects(ctx, e.a.ID, authz.User(id), authz.CanView, authz.TypeProject)
	e.must(err)
	if !slices.Equal(why.Projects(), listed) {
		e.Errorf("%s: explained %v, listed %v", when, why.Projects(), listed)
	}
	for _, p := range listed {
		if len(why.Reasons(p)) == 0 {
			e.Errorf("%s: project %d has no reason", when, p)
		}
		for _, relation := range []string{authz.CanEdit, authz.CanManage} {
			o := authz.Object{Type: authz.TypeProject, ID: p}
			ok, err := e.access.Check(ctx, e.a.ID, authz.User(id), relation, o)
			e.must(err)
			if why.Has(relation, o) != ok {
				e.Errorf("%s: %s on %d = %v, Check says %v", when, relation, p, !ok, ok)
			}
		}
	}
}

// TestAccessReasons is the done condition of TMS-14: the projects of a person
// and every reason for them.
func TestAccessReasons(t *testing.T) {
	e := newExplained(t)
	const internal = "IN view: internal viewer"
	admin := func(want int, method, path string, body any) obj {
		t.Helper()
		return e.call(want, "admin", "a/admin", method, path, body)
	}
	team := func(scope, id, role string) string {
		return "scopes/" + scope + "/" + id + "/roles/" + role + "/team/" + e.team.Uuid.String()
	}
	see := func(when, user string, want ...string) {
		t.Helper()
		e.expectWhy(when, "admin", "a/admin", user, want...)
	}

	see("nothing given", "agent", internal)

	// On the project itself, for a while.
	member := "projects/" + e.restrictedUUID + "/members/" + e.users["agent"].Uuid.String()
	e.as("boss", 200, "PUT", member, obj{"role": "editor", "temporary": obj{}})
	see("project member", "agent", internal, "RE edit: role editor on project RE to user agent C until")

	// Several reasons at once: a custom role for a team, a role for a department
	// the person is in through that team, and one on the organization.
	id := e.create("Planlayıcı", "view", "create_projects")
	admin(200, "PUT", team("department", e.ops, id), nil)
	admin(200, "PUT", "scopes/department/"+e.sales+"/roles/viewer/department/"+e.ops, nil)
	see("team and department", "lead",
		"IN view: role viewer on department Satış to department Operasyon; internal viewer",
		"RE view: role custom Planlayıcı on department Operasyon to team Ekip")
	admin(200, "PUT", e.role("organization", e.a.UUID.String(), "manager", "lead"), nil)
	see("organization", "lead",
		"IN manage: role viewer on department Satış to department Operasyon; role manager on organization Custom to user lead C; internal viewer",
		"RE manage: role custom Planlayıcı on department Operasyon to team Ekip; role manager on organization Custom to user lead C")
	see("not the others", "keeper", internal)

	// Private: only the person named on the project, and the owners. The admin
	// does not hear about it, not even in the total (checked in why).
	see("private, seen by the admin", "boss",
		"IN view: internal viewer",
		"RE manage: role manager on project RE to user boss C; role manager on department Operasyon to user boss C")
	e.expectWhy("private, seen by the person", "boss", "a/member", "boss",
		"IN view: internal viewer", "PR manage: role manager on project PR to user boss C",
		"RE manage: role manager on project RE to user boss C; role manager on department Operasyon to user boss C")
	e.exec(`INSERT INTO organization_member_roles (organization_id, member_id, role_id)
		SELECT om.organization_id, om.id, r.id FROM organization_members om, roles r
		WHERE om.organization_id = $1 AND om.user_id = $2 AND r.slug = 'owner' AND r.scope = 'tenant' AND r.organization_id IS NULL
		ON CONFLICT DO NOTHING`, e.a.ID, e.users["keeper"].ID)
	e.expectWhy("owner", "keeper", "a/member", "keeper",
		"IN manage: internal viewer; owner manager", "PR manage: owner manager", "RE manage: owner manager")
	e.expectWhy("private, seen by an owner", "keeper", "a/admin", "boss",
		"IN view: internal viewer", "PR manage: role manager on project PR to user boss C",
		"RE manage: role manager on project RE to user boss C; role manager on department Operasyon to user boss C")

	// Break-glass access is not a role.
	open := e.open("temp")
	see("break-glass", "temp", "IN manage: internal viewer; break_glass manager until", "RE manage: break_glass manager until")
	e.call(200, "temp", "a/glass", "POST", "break-glass/"+open+"/revoke", nil)
	see("break-glass ended", "temp", internal)

	// Outside its window a role is no reason.
	e.exec("UPDATE work_relation_tuples SET starts_at = now() + interval '1 day' WHERE organization_id = $1 AND expires_at IS NOT NULL", e.a.ID)
	see("not started", "agent", internal)
	e.exec("UPDATE work_relation_tuples SET starts_at = now() - interval '2 days', expires_at = now() - interval '1 day' WHERE organization_id = $1 AND expires_at IS NOT NULL", e.a.ID)
	see("expired", "agent", internal)
}

func TestAccessRequest(t *testing.T) {
	e := newExplained(t)

	// Who may ask about whom. The permission comes before the person.
	e.as("agent", 200, "GET", e.path("agent"), nil)
	e.as("agent", 403, "GET", e.path("boss"), nil)
	e.as("agent", 403, "GET", "members/"+e.a.UUID.String()+"/access", nil)
	e.as("boss", 403, "GET", e.path("agent"), nil) // managing roles is not enough
	e.call(403, "agent", "a/none", "GET", e.path("agent"), nil)
	e.call(404, "admin", "a/admin", "GET", "members/"+e.a.UUID.String()+"/access", nil)
	e.call(400, "admin", "a/admin", "GET", "members/x/access", nil)
	e.call(400, "admin", "a/admin", "GET", e.path("boss")+"?page=1", nil)

	// Another organization: its people are not found and it shows no project of a.
	if got := e.why("admin", "b/admin", "boss"); len(got) != 0 {
		t.Errorf("organization b shows %v", got)
	}
	e.exec("DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", e.b.ID, e.users["agent"].ID)
	e.call(404, "admin", "b/admin", "GET", e.path("agent"), nil)

	// Search, pages and archived projects.
	total := func(query string, want float64) {
		t.Helper()
		if got := e.call(200, "admin", "a/admin", "GET", e.path("boss")+query, nil)["total"]; got != want {
			t.Errorf("total of %q = %v, want %v", query, got, want)
		}
	}
	total("?q=re", 1)
	total("?limit=1&offset=1", 2)
	total("?archived=true", 0)
	e.as("boss", 200, "POST", "projects/"+e.restrictedUUID+"/archive", nil)
	total("?archived=true", 1)
	total("", 1)

	// The outer gate of the person.
	module := func(want bool) {
		t.Helper()
		if got := e.call(200, "admin", "a/admin", "GET", e.path("agent"), nil)["has_module_access"]; got != want {
			t.Errorf("has_module_access = %v, want %v", got, want)
		}
	}
	e.exec("DELETE FROM organization_member_roles WHERE organization_id = $1", e.a.ID)
	module(false)
	e.exec(`INSERT INTO organization_member_roles (organization_id, member_id, role_id)
		SELECT om.organization_id, om.id, r.id FROM organization_members om, roles r
		WHERE om.organization_id = $1 AND om.user_id = $2 AND r.slug = 'admin' AND r.scope = 'tenant' AND r.organization_id IS NULL`, e.a.ID, e.users["agent"].ID)
	module(true)
}

// TestOverviewFlags: what the screens offer matches what the API allows.
func TestOverviewFlags(t *testing.T) {
	e := newExplained(t)
	expect := func(when, user, org string, create, roles bool) {
		t.Helper()
		got := e.call(200, user, org, "GET", "", nil)
		if got["can_create_projects"] != create || got["can_manage_roles"] != roles {
			t.Errorf("%s = %v, want %v and %v", when, got, create, roles)
		}
	}
	expect("nobody", "agent", "a/member", false, false)
	expect("work admin without a role", "admin", "a/admin", false, true)
	expect("department manager", "boss", "a/member", true, true)
	expect("other organization", "boss", "b/member", false, false)
	e.call(200, "admin", "a/admin", "PUT", e.role("department", e.ops, "manager", "temp"), obj{"temporary": obj{}})
	expect("temporary manager", "temp", "a/member", false, true)
	e.as("boss", 200, "PUT", e.role("department", e.ops, e.create("Açan", "create_projects"), "agent"), nil)
	expect("custom role", "agent", "a/member", true, false)
	e.call(200, "admin", "a/admin", "PUT", e.role("team", e.team.Uuid.String(), "manager", "keeper"), nil)
	expect("team manager", "keeper", "a/member", false, true)

	// tenant.work.admin needs a role to open a project, an owner does not. The
	// owner's project is in the audit log and no role on the department is stored.
	project := obj{"name": "SA", "key": "SA", "privacy": "private", "owner_department_uuid": e.ops}
	e.call(403, "admin", "a/admin", "POST", "projects", project)
	e.exec(`INSERT INTO organization_member_roles (organization_id, member_id, role_id)
		SELECT om.organization_id, om.id, r.id FROM organization_members om, roles r
		WHERE om.organization_id = $1 AND om.user_id = $2 AND r.slug = 'owner' AND r.scope = 'tenant' AND r.organization_id IS NULL`, e.a.ID, e.users["admin"].ID)
	expect("owner without a role", "admin", "a/member", true, false)
	made := e.call(201, "admin", "a/member", "POST", "projects", project)
	var logged, stored int
	if err := e.pool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND resource_uuid = $2 AND action = 'work.projects.created'),
		(SELECT count(*) FROM work_relation_tuples WHERE organization_id = $1 AND object_type = 'department' AND subject_type = 'user' AND subject_id = $3)`,
		e.a.ID, made["uuid"], e.users["admin"].ID).Scan(&logged, &stored); err != nil || logged != 1 || stored != 0 {
		t.Errorf("owner's project: %d audit records, %d department roles, %v", logged, stored, err)
	}
}
