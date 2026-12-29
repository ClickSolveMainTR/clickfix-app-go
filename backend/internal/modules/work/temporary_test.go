package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestTemporaryAccess walks through temporary roles and project members over
// HTTP and then runs the expiry job (TMS-12).
func TestTemporaryAccess(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool, err := pgxpool.New(ctx, dsn)
	must(err)
	t.Cleanup(pool.Close)
	q := db.New(pool)
	suffix := uuid.NewString()[:8]
	scopes, ids, users, orgs := orgResolver{}, userLoader{}, map[string]db.User{}, map[string]orgctx.Scope{}
	for _, name := range []string{"a", "b"} {
		sc := orgctx.Scope{Slug: name, Name: name, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember}
		must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Temp') RETURNING id, uuid", "temp-"+name+"-"+suffix).Scan(&sc.ID, &sc.UUID))
		orgs[name] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess}
		scopes[name+"/member"] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}
		scopes[name+"/admin"] = sc
	}
	a, b := orgs["a"], orgs["b"]
	for _, name := range []string{"admin", "temp", "agent", "other"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "temp-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		must(err)
		users[name], ids[u.Uuid] = u, u.ID
		must(q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: a.ID, UserID: u.ID}))
		must(q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: b.ID, UserID: u.ID}))
	}
	t.Cleanup(func() {
		for _, sc := range orgs {
			for _, table := range []string{"outbox_events", "activity_events"} {
				_, _ = pool.Exec(ctx, "DELETE FROM "+table+" WHERE organization_id = $1", sc.ID)
			}
			_, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id = $1", sc.ID)
		}
		for _, u := range users {
			_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID)
		}
	})
	checkAudit(t, a.ID)
	dept := func(org int64, name string) string {
		t.Helper()
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org, Name: name, AiEnabled: true})
		must(err)
		return d.Uuid.String()
	}
	ops, sales, foreign := dept(a.ID, "Operasyon"), dept(a.ID, "Satış"), dept(b.ID, "Yabancı")

	access, err := authz.New(pool, q, nil, "test")
	must(err)
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{a.ID: true, b.ID: true}})
	rec := activity.NewRecorder(q, nil)
	work.RegisterRoleRoutes(mux, svc, handler.NewRoles(usecase.NewRoles(pool, q, access), rec), tokens, ids, scopes)
	work.RegisterProjectRoutes(mux, svc, handler.NewProjects(usecase.NewProjects(pool, q, access, access), rec), tokens, ids, scopes)

	type obj = map[string]any
	call := func(want int, as, org, method, path string, body any) obj {
		t.Helper()
		raw := []byte{}
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "/v1/work/"+path, bytes.NewReader(raw))
		token, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s in %s: %s %s %v = %d, want %d: %s", as, org, method, path, body, rr.Code, want, rr.Body)
		}
		var env struct {
			Data  obj
			Error obj
		}
		must(json.Unmarshal(rr.Body.Bytes(), &env))
		if env.Error != nil {
			return env.Error
		}
		return env.Data
	}
	const put, del, get, post, patch = http.MethodPut, http.MethodDelete, http.MethodGet, http.MethodPost, http.MethodPatch
	const day = 24 * time.Hour
	until := func(d time.Duration) obj { return obj{"temporary": obj{"expires_at": time.Now().Add(d)}} }
	role := func(dept, role, name string) string {
		return "scopes/department/" + dept + "/roles/" + role + "/user/" + users[name].Uuid.String()
	}
	length := func(item any) time.Duration {
		t.Helper()
		m := item.(obj)
		if m["expires_at"] == nil {
			return 0
		}
		s, err := time.Parse(time.RFC3339Nano, m["starts_at"].(string))
		must(err)
		e, err := time.Parse(time.RFC3339Nano, m["expires_at"].(string))
		must(err)
		return e.Sub(s)
	}
	roles := func(dept string) []any {
		t.Helper()
		return call(200, "admin", "a/admin", get, "scopes/department/"+dept+"/roles", nil)["items"].([]any)
	}

	// Roles: default length, limits, other organizations.
	call(200, "admin", "a/admin", put, role(ops, "manager", "temp"), obj{"temporary": obj{}})
	if got := roles(ops); len(got) != 1 || length(got[0]) != 7*day {
		t.Fatalf("default = %v", got)
	}
	call(400, "admin", "a/admin", put, role(ops, "viewer", "agent"), until(31*day))
	call(400, "admin", "a/admin", put, role(ops, "viewer", "agent"), until(-time.Hour))
	call(400, "admin", "a/admin", put, role(ops, "viewer", "agent"), obj{"temporary": "x"})
	call(404, "admin", "a/admin", put, role(foreign, "viewer", "agent"), until(day))

	// A temporary manager gives access up to their own end and takes any.
	call(200, "temp", "a/member", put, role(ops, "viewer", "agent"), until(day))
	call(403, "temp", "a/member", put, role(ops, "viewer", "agent"), until(8*day))
	call(403, "temp", "a/member", put, role(ops, "viewer", "agent"), nil)
	call(403, "temp", "a/member", put, role(ops, "manager", "temp"), nil)
	call(403, "temp", "a/member", put, role(ops, "manager", "temp"), until(8*day))
	call(200, "temp", "a/member", del, role(ops, "viewer", "agent"), nil)

	// Permanent stays permanent; temporary can become it.
	call(200, "admin", "a/admin", put, role(ops, "viewer", "agent"), until(day))
	call(200, "admin", "a/admin", put, role(ops, "viewer", "agent"), nil)
	if e := call(409, "admin", "a/admin", put, role(ops, "viewer", "agent"), until(day)); e["code"] != "WORK_ACCESS_PERMANENT" {
		t.Errorf("error = %v", e)
	}
	call(200, "admin", "a/admin", del, role(ops, "viewer", "agent"), nil)

	// Projects: opening and moving one gives lasting access.
	newProject := func(key, dept string) obj { return obj{"key": key, "name": key, "owner_department_uuid": dept} }
	call(403, "temp", "a/member", post, "projects", newProject("NOPE", ops))
	call(200, "admin", "a/admin", put, role(ops, "manager", "admin"), nil)
	id := "projects/" + call(201, "admin", "a/admin", post, "projects", newProject("TMP", ops))["uuid"].(string)
	call(200, "admin", "a/admin", del, role(ops, "manager", "admin"), nil)
	member := func(name string) string { return id + "/members/" + users[name].Uuid.String() }
	in := func(role string, temporary any) obj { return obj{"role": role, "temporary": temporary} }
	ends := func(d time.Duration) obj { return obj{"expires_at": time.Now().Add(d)} }
	call(200, "temp", "a/member", patch, id, obj{"name": "Yeni"})
	call(200, "admin", "a/admin", put, role(sales, "manager", "temp"), nil)
	call(403, "temp", "a/member", patch, id, obj{"owner_department_uuid": sales})
	call(403, "temp", "a/member", put, member("temp"), in("manager", nil))
	call(200, "temp", "a/member", put, member("agent"), in("editor", ends(day)))
	call(403, "temp", "a/member", put, member("agent"), in("editor", ends(8*day)))
	call(400, "admin", "a/admin", put, member("agent"), in("editor", ends(31*day)))
	if d := call(200, "agent", "a/member", get, id, nil); d["can_edit"] != true || d["can_manage"] != false {
		t.Errorf("temporary editor = %v", d)
	}

	// A temporary manager does not count as the last one.
	call(200, "admin", "a/admin", put, member("agent"), in("manager", obj{}))
	call(409, "admin", "a/admin", del, member("admin"), nil)
	call(409, "admin", "a/admin", put, member("admin"), in("manager", obj{}))
	call(200, "admin", "a/admin", put, member("other"), in("viewer", nil))
	if e := call(409, "admin", "a/admin", put, member("other"), in("editor", obj{})); e["code"] != "WORK_ACCESS_PERMANENT" {
		t.Errorf("error = %v", e)
	}
	// Changing the role of a temporary member leaves one role behind.
	call(200, "admin", "a/admin", put, member("agent"), in("viewer", obj{}))
	if d := call(200, "agent", "a/member", get, id, nil); d["can_edit"] != false {
		t.Errorf("lowered = %v", d)
	}
	for _, m := range call(200, "admin", "a/admin", get, id+"/members", nil)["items"].([]any) {
		if want := map[bool]time.Duration{true: 7 * day}[m.(obj)["name"] == "agent"]; length(m) != want {
			t.Errorf("member = %v, want %v", m, want)
		}
	}

	// Opening a private project would bring paused lasting roles back.
	call(200, "admin", "a/admin", put, role(ops, "manager", "agent"), nil)
	call(200, "admin", "a/admin", patch, id, obj{"privacy": "private"})
	call(200, "admin", "a/admin", put, member("agent"), in("manager", obj{}))
	call(403, "agent", "a/member", patch, id, obj{"privacy": "restricted"})
	call(200, "agent", "a/member", patch, id, obj{"name": "Gizli"})
	call(200, "admin", "a/admin", patch, id, obj{"privacy": "restricted"})
	call(200, "admin", "a/admin", del, role(ops, "manager", "agent"), nil)

	// The end: no access before the cleanup, and the cleanup takes only what is over.
	inB := role(foreign, "viewer", "agent")
	call(200, "admin", "b/admin", put, inB, until(day))
	call(200, "admin", "a/admin", put, role(ops, "viewer", "other"), until(day))
	call(200, "admin", "a/admin", post, id+"/archive", nil)
	const past = " SET starts_at = now() - interval '2 days', expires_at = now() - interval '1 second' WHERE organization_id = ANY($1) AND expires_at IS NOT NULL AND "
	must2 := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		must(err)
	}
	both := []int64{a.ID, b.ID}
	must2("UPDATE work_relation_tuples"+past+"subject_id <> $2", both, users["other"].ID)
	must2("UPDATE work_project_members"+past+"true", both)
	call(404, "agent", "a/member", get, id, nil)
	call(403, "temp", "a/member", get, "scopes/department/"+ops+"/roles", nil)
	if got := roles(ops); len(got) != 1 {
		t.Errorf("listed = %v", got)
	}
	if got := call(200, "admin", "a/admin", get, id+"/members", nil)["total"]; got != float64(2) {
		t.Errorf("members = %v", got)
	}

	list := func(org int64, sql string) []string {
		t.Helper()
		rows, err := pool.Query(ctx, sql, org)
		must(err)
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		must(err)
		return out
	}
	must2("DELETE FROM outbox_events WHERE organization_id = ANY($1)", both)
	expiry := usecase.NewExpiry(pool, q, access, rec)
	for range 2 { // the second run finds nothing of ours
		_, err := expiry.Sweep(ctx)
		must(err)
	}
	const eventsSQL = "SELECT event_name FROM outbox_events WHERE organization_id = $1 ORDER BY event_name"
	const auditSQL = "SELECT action FROM activity_events WHERE organization_id = $1 AND action LIKE '%expired' AND actor_user_id IS NULL ORDER BY action"
	for _, c := range []struct {
		org  int64
		sql  string
		want []string
	}{
		{a.ID, eventsSQL, []string{"work.project.member_removed", "work.role.revoked"}},
		{b.ID, eventsSQL, []string{"work.role.revoked"}},
		{a.ID, auditSQL, []string{"work.projects.member_expired", "work.roles.expired"}},
		{b.ID, auditSQL, []string{"work.roles.expired"}},
		{a.ID, "SELECT relation FROM work_relation_tuples WHERE organization_id = $1 AND expires_at IS NOT NULL", []string{"viewer"}},
		{b.ID, "SELECT relation FROM work_relation_tuples WHERE organization_id = $1", []string{}},
		{a.ID, "SELECT role FROM work_project_members WHERE organization_id = $1 ORDER BY role", []string{"manager", "viewer"}},
	} {
		if got := list(c.org, c.sql); !slices.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", c.sql, got, c.want)
		}
	}
}
