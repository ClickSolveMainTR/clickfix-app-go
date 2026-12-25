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
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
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

// projectResolver gives every caller tenant.work.access; "admin" also gets
// tenant.work.admin.
type projectResolver struct {
	orgs  map[string]int64
	admin int64
}

func (s projectResolver) Resolve(_ context.Context, ref string, userID int64) (orgctx.Scope, error) {
	id, ok := s.orgs[ref]
	if !ok {
		return orgctx.Scope{}, orgctx.ErrNotMember
	}
	perms := []string{rbac.PermTenantWorkAccess}
	if userID == s.admin {
		perms = append(perms, rbac.PermTenantWorkAdmin)
	}
	return orgctx.Scope{ID: id, UUID: uuid.New(), Slug: ref, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember, Permissions: perms}, nil
}

// TestProjects covers TMS-20 over HTTP: create, access per role, members,
// departments, environments, archiving, isolation, events and audit.
func TestProjects(t *testing.T) {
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
	suffix := uuid.NewString()[:8]
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "ali", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "proj-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "P", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs := map[string]int64{}
	var orgA uuid.UUID
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Proj " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgs[name] = o.ID
		if name == "a" {
			orgA = o.UUID
			for _, m := range []string{"ali", "outsider"} {
				if _, err := orgSvc.AddMember(ctx, o.UUID, users[m].Uuid, "agent"); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	orgIDs := []int64{orgs["a"], orgs["b"]}
	t.Cleanup(func() {
		for _, stmt := range []string{"DELETE FROM outbox_events WHERE organization_id = ANY($1)", "DELETE FROM activity_events WHERE organization_id = ANY($1)", "DELETE FROM organizations WHERE id = ANY($1)"} {
			if _, err := pool.Exec(ctx, stmt, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	checkAudit(t, orgs["a"])
	department := func(org, name string) string {
		t.Helper()
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs[org], Name: name, AiEnabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return d.Uuid.String()
	}
	software, sales, foreign := department("a", "Yazılım"), department("a", "Satış"), department("b", "Yabancı")

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	enabled := map[int64]bool{orgs["a"]: true, orgs["b"]: true}
	work.RegisterProjectRoutes(mux, usecase.New(stubEntitlements{enabled: enabled}),
		handler.NewProjects(usecase.NewProjects(pool, q, az, az), activity.NewRecorder(q, nil)), tokens, ids, projectResolver{orgs: orgs, admin: users["admin"].ID})

	type obj = map[string]any
	call := func(as, org, method, path string, body any, want int) obj {
		t.Helper()
		raw := []byte{}
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "/v1/work/projects"+path, bytes.NewReader(raw))
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s %s in %s = %d, want %d: %s", as, method, path, org, rr.Code, want, rr.Body)
		}
		var env struct{ Data obj }
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		return env.Data
	}
	const get, post, patch, put, del = http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete
	total := func(as, org, query string, want float64) {
		t.Helper()
		if got := call(as, org, get, query, nil, 200)["total"]; got != want {
			t.Fatalf("%s list %s%s = %v, want %v", as, org, query, got, want)
		}
	}

	// Create.
	in := func(key string) obj {
		return obj{"key": key, "name": "Mobil " + key, "owner_department_uuid": software, "privacy": "restricted"}
	}
	call("ali", "a", post, "", in("MOB"), 403) // does not manage the department
	call("admin", "a", post, "", in("mob"), 400)
	call("admin", "a", post, "", obj{"key": "MOB", "name": "x"}, 400)
	call("admin", "a", post, "", obj{"key": "MOB", "name": "x", "owner_department_uuid": foreign}, 400)
	// The organization's owner and tenant.work.admin open no project without a
	// role in the department (TMS-14).
	call("admin", "a", post, "", in("MOB"), 403)
	for _, dept := range []struct{ org, id string }{{"a", software}, {"a", sales}, {"b", foreign}} {
		d, err := q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: orgs[dept.org], Uuid: uuid.MustParse(dept.id)})
		if err != nil {
			t.Fatal(err)
		}
		if err := az.Write(ctx, q, orgs[dept.org], []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: d.ID}, Relation: authz.Manager, Subject: authz.User(users["admin"].ID)}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	p := call("admin", "a", post, "", in("MOB"), 201)
	if p["can_manage"] != true || p["privacy"] != "restricted" {
		t.Fatalf("created = %v", p)
	}
	id := "/" + p["uuid"].(string)
	call("admin", "a", post, "", in("MOB"), 409)

	// Access per role.
	ali := id + "/members/" + users["ali"].Uuid.String()
	admin := id + "/members/" + users["admin"].Uuid.String()
	call("ali", "a", get, id, nil, 404)
	total("ali", "a", "", 0)
	call("ali", "a", put, ali, obj{"role": "manager"}, 404)
	call("admin", "a", put, ali, obj{"role": "owner"}, 400)
	call("admin", "a", put, ali, obj{"role": "viewer"}, 200)
	call("admin", "a", put, ali, obj{"role": "viewer"}, 200) // no change, no event
	if d := call("ali", "a", get, id, nil, 200); d["can_edit"] != false || d["can_manage"] != false {
		t.Fatalf("viewer = %v", d)
	}
	total("ali", "a", "", 1)
	total("ali", "a", "?q=mob", 1)
	total("ali", "a", "?q=%25", 0)
	total("ali", "a", "?department="+sales, 0)
	total("ali", "a", id+"/members", 2)
	call("outsider", "a", get, id+"/members", nil, 404)
	for _, c := range [][3]any{
		{patch, id, obj{"name": "x"}},
		{post, id + "/archive", nil},
		{put, ali, obj{"role": "manager"}},
		{del, admin, nil},
		{put, id + "/departments", obj{"department_uuids": []string{}}},
		{post, id + "/environments", obj{"kind": "prod", "name": "x"}},
	} {
		call("ali", "a", c[0].(string), c[1].(string), c[2], 403)
	}

	// The last manager stays.
	call("admin", "a", del, admin, nil, 409)
	call("admin", "a", put, admin, obj{"role": "viewer"}, 409)

	// A project manager who manages no department cannot move the project.
	call("admin", "a", put, ali, obj{"role": "manager"}, 200)
	call("ali", "a", patch, id, obj{"owner_department_uuid": sales}, 403)
	if d := call("ali", "a", patch, id, obj{"name": " Mobil 2 ", "owner_department_uuid": software}, 200); d["name"] != "Mobil 2" {
		t.Fatalf("updated = %v", d)
	}
	call("admin", "a", patch, id, obj{"owner_department_uuid": sales}, 200)

	// Departments and environments.
	call("admin", "a", put, id+"/departments", obj{"department_uuids": []string{software, foreign}}, 400)
	if d := call("admin", "a", put, id+"/departments", obj{"department_uuids": []string{software, software}}, 200); len(d["departments"].([]any)) != 1 {
		t.Fatalf("departments = %v", d)
	}
	call("admin", "a", post, id+"/environments", obj{"kind": "prod", "name": "Canlı", "url": "javascript:alert(1)"}, 400)
	env := call("admin", "a", post, id+"/environments", obj{"kind": "prod", "name": "Canlı", "url": "https://example.test"}, 201)
	call("admin", "a", post, id+"/environments", obj{"kind": "dev", "name": "CANLI"}, 201)
	call("admin", "a", post, id+"/environments", obj{"kind": "dev", "name": "Canlı"}, 409)
	envPath := id + "/environments/" + env["uuid"].(string)
	if e := call("admin", "a", patch, envPath, obj{"url": ""}, 200); e["url"] != "" || e["name"] != "Canlı" {
		t.Fatalf("environment = %v", e)
	}
	call("admin", "a", del, envPath, nil, 200)
	call("admin", "a", del, envPath, nil, 404)

	// Isolation: the same user through organization B.
	total("admin", "b", "", 0)
	call("admin", "b", get, id, nil, 404)
	call("admin", "b", patch, id, obj{"name": "x"}, 404)
	inB := call("admin", "b", post, "", obj{"key": "MOB", "name": "B", "owner_department_uuid": foreign}, 201)
	call("admin", "b", put, "/"+inB["uuid"].(string)+"/members/"+users["ali"].Uuid.String(), obj{"role": "viewer"}, 404)

	// Archived projects are read-only, keep their key and can be opened again.
	call("admin", "a", post, id+"/archive", nil, 200)
	call("admin", "a", post, id+"/archive", nil, 200)
	total("admin", "a", "", 0)
	total("admin", "a", "?archived=true", 1)
	call("admin", "a", patch, id, obj{"name": "x"}, 409)
	call("admin", "a", del, ali, nil, 409)
	call("admin", "a", post, "", in("MOB"), 409)
	call("admin", "a", post, id+"/unarchive", nil, 200)
	call("admin", "a", del, ali, nil, 200)
	call("ali", "a", get, id, nil, 404)

	// Leaving the organization ends the access; coming back does not restore it.
	call("admin", "a", put, ali, obj{"role": "editor"}, 200)
	call("ali", "a", get, id, nil, 200)
	if _, err := pool.Exec(ctx, "DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", orgs["a"], users["ali"].ID); err != nil {
		t.Fatal(err)
	}
	call("ali", "a", get, id, nil, 404)
	if _, err := orgSvc.AddMember(ctx, orgA, users["ali"].Uuid, "agent"); err != nil {
		t.Fatal(err)
	}
	call("ali", "a", get, id, nil, 404)

	column := func(sql string) (out []string) {
		t.Helper()
		rows, err := pool.Query(ctx, sql, orgs["a"])
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		return out
	}
	want := []string{"created", "member_set", "member_set", "updated", "updated", "updated", "updated", "updated", "updated", "updated", "archived", "unarchived", "member_removed", "member_set"}
	for i := range want {
		want[i] = "work.project." + want[i]
	}
	if got := column("SELECT event_name FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.project.%' ORDER BY id"); !slices.Equal(got, want) {
		t.Fatalf("events = %v\nwant %v", got, want)
	}
	if got := column("SELECT action FROM activity_events WHERE organization_id = $1 AND action LIKE 'work.projects.%' ORDER BY id"); len(got) != len(want) {
		t.Fatalf("audit = %v", got)
	}

	// Roles on the owner department reach the project, except a private one.
	var salesID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM departments WHERE uuid = $1", sales).Scan(&salesID); err != nil {
		t.Fatal(err)
	}
	lead := []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: salesID}, Relation: authz.Manager, Subject: authz.User(users["ali"].ID)}}
	if err := az.Write(ctx, q, orgs["a"], lead, nil); err != nil {
		t.Fatal(err)
	}
	if d := call("ali", "a", get, id, nil, 200); d["can_manage"] != true {
		t.Fatalf("department manager = %v", d)
	}
	call("admin", "a", patch, id, obj{"owner_department_uuid": software}, 200)
	call("ali", "a", get, id, nil, 404)
	call("admin", "a", patch, id, obj{"owner_department_uuid": sales}, 200)
	total("ali", "a", "", 1)
	call("admin", "a", patch, id, obj{"privacy": "private"}, 200)
	call("ali", "a", get, id, nil, 404)
	total("ali", "a", "", 0)
	call("admin", "a", get, id, nil, 200)
	call("admin", "a", patch, id, obj{"privacy": "restricted"}, 200)
	call("ali", "a", get, id, nil, 200)

	// Without a manager named on it, a private project would be out of reach.
	if _, err := pool.Exec(ctx, "DELETE FROM work_project_members WHERE organization_id = $1 AND user_id = $2", orgs["a"], users["admin"].ID); err != nil {
		t.Fatal(err)
	}
	call("ali", "a", patch, id, obj{"privacy": "private"}, 409)

	// Every member of the organization sees an internal project, read-only.
	call("outsider", "a", get, id, nil, 404)
	call("ali", "a", patch, id, obj{"privacy": "internal"}, 200)
	if d := call("outsider", "a", get, id, nil, 200); d["can_edit"] != false || d["can_manage"] != false {
		t.Fatalf("internal project = %v", d)
	}
	total("outsider", "a", "", 1)
	call("outsider", "a", patch, id, obj{"name": "x"}, 403)

	// The organization owner (admin) manages a private project without being on it.
	call("ali", "a", put, ali, obj{"role": "manager"}, 200)
	call("ali", "a", patch, id, obj{"privacy": "private"}, 200)
	call("outsider", "a", get, id, nil, 404)
	if d := call("admin", "a", get, id, nil, 200); d["can_manage"] != true {
		t.Fatalf("owner on a private project = %v", d)
	}
	call("admin", "a", put, id+"/members/"+users["outsider"].Uuid.String(), obj{"role": "manager"}, 200)

	// Module off: 404 on every project route.
	enabled[orgs["a"]] = false
	call("admin", "a", get, "", nil, 404)
}
