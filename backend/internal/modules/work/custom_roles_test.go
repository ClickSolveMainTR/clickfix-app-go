package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type obj = map[string]any

// customRoles is two organizations with people, departments and a server.
type customRoles struct {
	*testing.T
	pool  *pgxpool.Pool
	q     *db.Queries
	mux   *http.ServeMux
	token *jwt.Manager
	users map[string]db.User
	a, b  orgctx.Scope
	// Departments of a, one of b, and a team in ops led by "lead".
	ops, sales, foreign string
	team                db.Team
	rec                 *activity.Recorder
	access              *authz.Service
	// direct are audit actions a test writes only to the work audit log
	// (checkAudit).
	direct []string
}

func newCustomRoles(t *testing.T) *customRoles {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	c := &customRoles{T: t, users: map[string]db.User{}}
	var err error
	c.pool, err = pgxpool.New(ctx, dsn)
	c.must(err)
	t.Cleanup(c.pool.Close)
	c.q = db.New(c.pool)
	suffix := uuid.NewString()[:8]
	scopes, ids := orgResolver{}, userLoader{}
	for _, name := range []string{"a", "b"} {
		sc := orgctx.Scope{Slug: name, Name: name, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember}
		c.must(c.pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Custom') RETURNING id, uuid", "custom-"+name+"-"+suffix).Scan(&sc.ID, &sc.UUID))
		if name == "a" {
			c.a = sc
		} else {
			c.b = sc
		}
		sc.Permissions = []string{rbac.PermTenantWorkAccess}
		scopes[name+"/member"] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}
		scopes[name+"/admin"] = sc
	}
	for _, name := range []string{"admin", "boss", "sales", "lead", "agent", "keeper", "temp"} {
		u, err := c.q.CreateUser(ctx, db.CreateUserParams{Email: "custom-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "C", Status: "active"})
		c.must(err)
		c.users[name], ids[u.Uuid] = u, u.ID
		for _, org := range []int64{c.a.ID, c.b.ID} {
			c.must(c.q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: org, UserID: u.ID}))
		}
	}
	t.Cleanup(func() {
		for _, org := range []int64{c.a.ID, c.b.ID} {
			for _, table := range []string{"outbox_events", "activity_events"} {
				_, _ = c.pool.Exec(ctx, "DELETE FROM "+table+" WHERE organization_id = $1", org)
			}
			_, _ = c.pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", org)
		}
		for _, u := range c.users {
			_, _ = c.pool.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID)
		}
	})
	t.Cleanup(func() { checkAudit(t, c.a.ID, c.direct...) }) // runs before the rows are deleted
	dept := func(org int64, name string) string {
		d, err := c.q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org, Name: name, AiEnabled: true})
		c.must(err)
		return d.Uuid.String()
	}
	c.ops, c.sales, c.foreign = dept(c.a.ID, "Operasyon"), dept(c.a.ID, "Satış"), dept(c.b.ID, "Yabancı")
	c.team, err = c.q.CreateTeam(ctx, db.CreateTeamParams{OrganizationID: c.a.ID, Name: "Ekip", Skills: []string{}})
	c.must(err)
	c.moveTeam(c.ops)
	c.must(c.q.UpsertTeamMember(ctx, db.UpsertTeamMemberParams{OrganizationID: c.a.ID, TeamID: c.team.ID, UserID: c.users["lead"].ID, Role: "lead"}))

	c.access, err = authz.New(c.pool, c.q, nil, "test")
	c.must(err)
	c.token, err = jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	c.must(err)
	c.mux = http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{c.a.ID: true, c.b.ID: true}})
	c.rec = activity.NewRecorder(c.q, nil)
	work.RegisterRoleRoutes(c.mux, svc, handler.NewRoles(usecase.NewRoles(c.pool, c.q, c.access), c.rec), c.token, ids, scopes)
	work.RegisterProjectRoutes(c.mux, svc, handler.NewProjects(usecase.NewProjects(c.pool, c.q, c.access, c.access), c.rec), c.token, ids, scopes)
	c.call(200, "admin", "a/admin", "PUT", c.role("department", c.ops, "manager", "boss"), nil)
	c.call(200, "admin", "a/admin", "PUT", c.role("department", c.sales, "manager", "sales"), nil)
	return c
}

func (c *customRoles) must(err error) {
	c.Helper()
	if err != nil {
		c.Fatal(err)
	}
}

func (c *customRoles) moveTeam(dept string) {
	c.Helper()
	_, err := c.pool.Exec(context.Background(), "UPDATE teams SET department_id = (SELECT id FROM departments WHERE uuid = $1) WHERE id = $2", dept, c.team.ID)
	c.must(err)
}

// role is the path that gives a role on a scope to a person.
func (c *customRoles) role(scope, id, role, user string) string {
	return "scopes/" + scope + "/" + id + "/roles/" + role + "/user/" + c.users[user].Uuid.String()
}

func (c *customRoles) call(want int, as, org, method, path string, body any) obj {
	c.Helper()
	raw := []byte{}
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, strings.TrimSuffix("/v1/work/"+path, "/"), bytes.NewReader(raw))
	token, _, _ := c.token.IssueAccess(jwt.AccessInput{UserID: c.users[as].Uuid})
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set(orgctx.HeaderName, org)
	rr := httptest.NewRecorder()
	c.mux.ServeHTTP(rr, req)
	if rr.Code != want {
		c.Fatalf("%s in %s: %s %s %v = %d, want %d: %s", as, org, method, path, body, rr.Code, want, rr.Body)
	}
	var env struct{ Data, Error obj }
	c.must(json.Unmarshal(rr.Body.Bytes(), &env))
	if env.Error != nil {
		return env.Error
	}
	return env.Data
}

// as calls as a member of organization a without tenant.work.admin.
func (c *customRoles) as(user string, want int, method, path string, body any) obj {
	c.Helper()
	return c.call(want, user, "a/member", method, path, body)
}

// create makes a role in ops as its manager and returns the uuid.
func (c *customRoles) create(name string, permissions ...string) string {
	c.Helper()
	return c.as("boss", 201, "POST", "departments/"+c.ops+"/roles", obj{"name": name, "permissions": permissions})["uuid"].(string)
}

func field(t *testing.T, e obj) string {
	t.Helper()
	details, _ := e["details"].([]any)
	if len(details) != 1 {
		t.Fatalf("details = %v, want one", e)
	}
	d := details[0].(obj)
	return d["field"].(string) + " " + d["code"].(string)
}

// TestCustomRoleEscalation is the done condition of TMS-9: nobody gets a
// permission into a role, or gives a role, that is more than they have.
func TestCustomRoleEscalation(t *testing.T) {
	c := newCustomRoles(t)
	roles := "departments/" + c.ops + "/roles"
	keeper := c.create("Rol sorumlusu", "manage_roles")
	c.as("boss", 200, "PUT", c.role("department", c.ops, keeper, "keeper"), nil)

	// The keeper has view and manage_roles only.
	for _, p := range []string{"edit", "create_projects", "edit_project_settings", "manage_members"} {
		e := c.as("keeper", 400, "POST", roles, obj{"name": "Fazla", "permissions": []string{"view", p}})
		if got := field(t, e); got != "permissions.1 forbidden" {
			t.Errorf("%s: %s", p, got)
		}
	}
	own := c.as("keeper", 201, "POST", roles, obj{"name": "Kendi", "permissions": []string{"manage_roles"}})["uuid"].(string)
	for _, id := range []string{own, keeper} {
		if got := field(t, c.as("keeper", 400, "PATCH", "roles/"+id, obj{"permissions": []string{"manage_roles", "edit"}})); got != "permissions.1 forbidden" {
			t.Errorf("own role: %s", got)
		}
	}
	// Bigger roles cannot be given, taken, changed or deleted.
	big := c.create("Editör", "edit")
	for _, role := range []string{"manager", "editor", big} {
		c.as("keeper", 403, "PUT", c.role("department", c.ops, role, "keeper"), nil)
	}
	c.as("keeper", 403, "DELETE", c.role("department", c.ops, "manager", "boss"), nil)
	c.as("keeper", 403, "PATCH", "roles/"+big, obj{"name": "Benim"})
	c.as("keeper", 403, "DELETE", "roles/"+big, nil)
	// What they do have they may give.
	c.as("keeper", 200, "PUT", c.role("department", c.ops, "viewer", "agent"), nil)
	c.as("keeper", 200, "PUT", c.role("team", c.team.Uuid.String(), own, "agent"), nil)
	c.as("keeper", 200, "DELETE", c.role("team", c.team.Uuid.String(), own, "agent"), nil)

	meta := c.as("keeper", 200, "GET", roles+"/meta", nil)["permissions"].([]any)
	allowed := []string{}
	for _, m := range meta {
		if m.(obj)["allowed"].(bool) {
			allowed = append(allowed, m.(obj)["key"].(string))
		}
	}
	if len(meta) != 6 || !slices.Equal(allowed, []string{"view", "manage_roles"}) {
		t.Errorf("meta: %d permissions, allowed %v", len(meta), allowed)
	}

	// A team lead, the manager of another department and a stranger get nothing.
	for _, user := range []string{"lead", "sales", "temp"} {
		c.as(user, 403, "POST", roles, obj{"name": "X", "permissions": []string{"view"}})
		c.as(user, 403, "GET", roles, nil)
		c.as(user, 403, "GET", roles+"/meta", nil)
		c.as(user, 403, "GET", "roles/"+own, nil)
		c.as(user, 403, "PATCH", "roles/"+own, obj{"name": "X"})
		c.as(user, 403, "DELETE", "roles/"+own, nil)
		c.as(user, 403, "PUT", c.role("department", c.ops, own, user), nil)
	}
	// tenant.work.admin may do anything.
	c.call(200, "admin", "a/admin", "PATCH", "roles/"+own, obj{"permissions": []string{"edit", "manage_roles"}})
}

// TestCustomRoleTime: a role has no end, so a temporary manager makes none, and
// nobody gives one for longer than they have it.
func TestCustomRoleTime(t *testing.T) {
	c := newCustomRoles(t)
	until := func(d time.Duration) obj { return obj{"temporary": obj{"expires_at": time.Now().Add(d)}} }
	const day = 24 * time.Hour
	c.as("boss", 200, "PUT", c.role("department", c.ops, "manager", "temp"), until(5*day))
	role := c.create("Üye sorumlusu", "manage_members")
	c.as("temp", 403, "POST", "departments/"+c.ops+"/roles", obj{"name": "Kalıcı", "permissions": []string{"view"}})
	c.as("temp", 403, "PATCH", "roles/"+role, obj{"name": "Kalıcı"})
	c.as("temp", 200, "GET", "roles/"+role, nil)
	give := c.role("department", c.ops, role, "agent")
	c.as("temp", 403, "PUT", give, nil)
	c.as("temp", 403, "PUT", give, until(6*day))
	c.as("temp", 200, "PUT", give, until(4*day))
	item := c.as("boss", 200, "GET", "scopes/department/"+c.ops+"/roles", nil)["items"].([]any)
	last := item[len(item)-1].(obj)
	if last["role"] != "custom" || last["custom_role"].(obj)["uuid"] != role || last["expires_at"] == nil {
		t.Errorf("listed as %v", last)
	}

	// The clean-up job removes it and records which role it was.
	_, err := c.pool.Exec(context.Background(), "UPDATE work_relation_tuples SET starts_at = now() - interval '2 days', expires_at = now() - interval '1 day' WHERE organization_id = $1 AND role_id IS NOT NULL", c.a.ID)
	c.must(err)
	if ok, err := c.access.Check(context.Background(), c.a.ID, authz.User(c.users["agent"].ID), authz.CanView, c.object()); err != nil || ok {
		t.Errorf("expired role still counts: %v, %v", ok, err)
	}
	// An expired role is not in use.
	if n := c.as("boss", 200, "GET", "roles/"+role, nil)["assignment_count"]; n != float64(0) {
		t.Errorf("assignment_count = %v", n)
	}
	_, err = usecase.NewExpiry(c.pool, c.q, c.access, c.rec).Sweep(context.Background())
	c.must(err)
	var n int
	c.must(c.pool.QueryRow(context.Background(), "SELECT COUNT(*) FROM activity_events WHERE organization_id = $1 AND action = 'work.roles.expired' AND payload->>'role' = $2", c.a.ID, role).Scan(&n))
	if n != 1 {
		t.Errorf("%d expiry records, want 1", n)
	}
}

// object is department ops.
func (c *customRoles) object() authz.Object {
	c.Helper()
	d, err := c.q.GetDepartmentByUUID(context.Background(), db.GetDepartmentByUUIDParams{OrganizationID: c.a.ID, Uuid: uuid.MustParse(c.ops)})
	c.must(err)
	return authz.Object{Type: authz.TypeDepartment, ID: d.ID}
}

// TestCustomRoleOnMovedTeam: a role stays on a team that moves away, but only
// somebody who has the permissions there too may change it.
func TestCustomRoleOnMovedTeam(t *testing.T) {
	c := newCustomRoles(t)
	team := c.team.Uuid.String()
	role := c.create("Gözlemci", "view")
	give := c.role("team", team, role, "agent")
	c.as("boss", 200, "PUT", give, nil)
	c.moveTeam(c.sales)
	c.as("boss", 403, "PATCH", "roles/"+role, obj{"permissions": []string{"edit"}})
	// It belongs to ops, so it can no longer be given in sales, only taken away.
	c.as("sales", 404, "PUT", c.role("team", team, role, "temp"), nil)
	c.as("sales", 200, "DELETE", give, nil)
	c.as("boss", 200, "PATCH", "roles/"+role, obj{"permissions": []string{"edit"}})
}

func TestCustomRoleOnProjects(t *testing.T) {
	c := newCustomRoles(t)
	member := func(p, user string) string { return "projects/" + p + "/members/" + c.users[user].Uuid.String() }
	create := func(as string, want int, key, dept string) obj {
		t.Helper()
		return c.as(as, want, "POST", "projects", obj{"key": key, "name": key, "privacy": "restricted", "owner_department_uuid": dept})
	}
	p := create("boss", 201, "OPS", c.ops)["uuid"].(string)
	c.as("agent", 404, "GET", "projects/"+p, nil)

	// Members only. The role is on the department: a
	// role on a team does not reach projects.
	people := c.create("Üyeler", "manage_members")
	c.as("boss", 200, "PUT", c.role("department", c.ops, people, "agent"), nil)
	got := c.as("agent", 200, "GET", "projects/"+p, nil)
	if got["can_manage_members"] != true || got["can_manage"] != false || got["can_edit"] != false || got["can_edit_settings"] != false {
		t.Errorf("flags: %v", got)
	}
	c.as("agent", 200, "PUT", member(p, "keeper"), obj{"role": "viewer"})
	c.as("agent", 403, "PUT", member(p, "keeper"), obj{"role": "editor"})
	c.as("agent", 403, "PUT", member(p, "agent"), obj{"role": "manager"})
	c.as("agent", 403, "PUT", member(p, "boss"), obj{"role": "viewer"})
	c.as("agent", 403, "DELETE", member(p, "boss"), nil)
	c.as("agent", 200, "DELETE", member(p, "keeper"), nil)
	c.as("agent", 403, "PATCH", "projects/"+p, obj{"name": "Yeni"})
	c.as("agent", 403, "POST", "projects/"+p+"/archive", nil)
	create("agent", 403, "AGN", c.ops)

	// A changed role counts at once.
	c.as("boss", 200, "PATCH", "roles/"+people, obj{"permissions": []string{"edit_project_settings"}})
	c.as("agent", 403, "PUT", member(p, "keeper"), obj{"role": "viewer"})
	// The form sends every field; only name and description may differ.
	c.as("agent", 200, "PATCH", "projects/"+p, obj{"key": "OPS", "name": "Yeni", "description": "D", "privacy": "restricted", "owner_department_uuid": c.ops})
	c.as("agent", 201, "POST", "projects/"+p+"/environments", obj{"kind": "dev", "name": "Dev"})
	c.as("agent", 200, "PUT", "projects/"+p+"/departments", obj{"department_uuids": []string{c.sales}})
	for name, v := range map[string]string{"key": "YENI", "privacy": "internal", "owner_department_uuid": c.sales} {
		c.as("agent", 403, "PATCH", "projects/"+p, obj{name: v})
	}

	// Opening projects makes the person manager of the new one only.
	c.as("boss", 200, "PATCH", "roles/"+people, obj{"permissions": []string{"create_projects"}})
	mine := create("agent", 201, "AGN", c.ops)["uuid"].(string)
	create("agent", 403, "SAL", c.sales)
	c.as("agent", 200, "PUT", member(mine, "keeper"), obj{"role": "manager"})
	c.as("agent", 403, "PUT", member(p, "keeper"), obj{"role": "viewer"})

	// Custom roles do not reach a private project.
	c.as("boss", 200, "PATCH", "projects/"+p, obj{"privacy": "private"})
	c.as("agent", 404, "GET", "projects/"+p, nil)
}

func TestCustomRoleLifecycle(t *testing.T) {
	c := newCustomRoles(t)
	roles := "departments/" + c.ops + "/roles"
	for want, in := range map[string]obj{
		"name required":         {"permissions": []string{"view"}},
		"name invalid":          {"name": " ", "permissions": []string{"view"}},
		"permissions required":  {"name": "X"},
		"permissions.0 unknown": {"name": "X", "permissions": []string{"can_manage"}},
	} {
		if got := field(t, c.as("boss", 400, "POST", roles, in)); got != want {
			t.Errorf("%v: %s, want %s", in, got, want)
		}
	}
	r := c.as("boss", 201, "POST", roles, obj{"name": " Ekip ", "permissions": []string{"manage_members", "edit", "edit"}})
	id := r["uuid"].(string)
	if raw, _ := json.Marshal(r["permissions"]); string(raw) != `["view","edit","manage_members"]` || r["name"] != "Ekip" || r["department_uuid"] != c.ops {
		t.Errorf("created %v", r)
	}
	c.as("boss", 409, "POST", roles, obj{"name": "ekip", "permissions": []string{"view"}})
	// The same name in another department is fine.
	c.as("sales", 201, "POST", "departments/"+c.sales+"/roles", obj{"name": "Ekip", "permissions": []string{"view"}})
	if total := c.as("boss", 200, "GET", roles, nil)["total"]; total != float64(1) {
		t.Errorf("total = %v", total)
	}

	// Given to the members of a team, on the department.
	give := "scopes/department/" + c.ops + "/roles/" + id + "/team/" + c.team.Uuid.String()
	c.as("boss", 200, "PUT", give, nil)
	c.as("boss", 200, "PUT", give, nil)
	c.as("boss", 409, "DELETE", "roles/"+id, nil)
	ctx := context.Background()
	can := func(relation string) bool {
		t.Helper()
		ok, err := c.access.Check(ctx, c.a.ID, authz.User(c.users["lead"].ID), relation, c.object())
		c.must(err)
		return ok
	}
	if !can(authz.CanEdit) || !can(authz.CanManageMembers) || can(authz.CanManageRoles) || can(authz.CanManage) {
		t.Error("the team has not exactly the permissions of the role")
	}
	// Only on its department and the teams in it, never the organization.
	c.call(404, "admin", "a/admin", "PUT", c.role("department", c.sales, id, "agent"), nil)
	c.call(404, "admin", "a/admin", "PUT", c.role("organization", c.a.UUID.String(), id, "agent"), nil)
	c.call(404, "admin", "a/admin", "DELETE", c.role("organization", c.a.UUID.String(), id, "agent"), nil)
	c.call(404, "admin", "a/admin", "PUT", c.role("department", c.ops, uuid.Nil.String(), "agent"), nil)

	// Another organization finds nothing, not even with tenant.work.admin.
	c.call(404, "admin", "b/admin", "GET", roles, nil)
	c.call(404, "admin", "b/admin", "GET", roles+"/meta", nil)
	c.call(404, "admin", "b/admin", "POST", roles, obj{"name": "X", "permissions": []string{"view"}})
	c.call(404, "admin", "b/admin", "GET", "roles/"+id, nil)
	c.call(404, "admin", "b/admin", "PATCH", "roles/"+id, obj{"name": "X"})
	c.call(404, "admin", "b/admin", "DELETE", "roles/"+id, nil)
	c.call(404, "admin", "b/admin", "PUT", c.role("department", c.foreign, id, "agent"), nil)

	c.as("boss", 200, "PATCH", "roles/"+id, obj{"name": "Ekip"}) // changes nothing
	c.as("boss", 200, "DELETE", give, nil)
	if can(authz.CanView) {
		t.Error("the role still counts after it was taken away")
	}
	c.as("boss", 200, "DELETE", "roles/"+id, nil)
	c.as("boss", 404, "GET", "roles/"+id, nil)
	for query, want := range map[string]int{
		"SELECT COUNT(*) FROM activity_events WHERE organization_id = $1 AND action = 'work.custom_roles.created'": 2,
		"SELECT COUNT(*) FROM activity_events WHERE organization_id = $1 AND action = 'work.custom_roles.updated'": 0,
		"SELECT COUNT(*) FROM activity_events WHERE organization_id = $1 AND action = 'work.custom_roles.deleted'": 1,
		"SELECT COUNT(*) FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.custom_role.%'":   3,
	} {
		var n int
		c.must(c.pool.QueryRow(ctx, query, c.a.ID).Scan(&n))
		if n != want {
			t.Errorf("%s = %d, want %d", query, n, want)
		}
	}
}
