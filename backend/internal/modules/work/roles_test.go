package work_test

import (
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
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type userLoader map[uuid.UUID]int64

func (l userLoader) LoadPrincipal(_ *http.Request, c jwt.Claims) (authctx.Principal, error) {
	id := uuid.MustParse(c.Subject)
	return authctx.Principal{UserID: id, UserInternal: l[id]}, nil
}

// orgResolver answers "<org>/<permission set>"; every user is in every scope.
type orgResolver map[string]orgctx.Scope

func (r orgResolver) Resolve(_ context.Context, ref string, _ int64) (orgctx.Scope, error) {
	if sc, ok := r[ref]; ok {
		return sc, nil
	}
	return orgctx.Scope{}, orgctx.ErrNotMember
}

func TestRoleRoutes(t *testing.T) {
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
	defer pool.Close()
	q := db.New(pool)
	suffix := uuid.NewString()[:8]
	scopes, ids, users := orgResolver{}, userLoader{}, map[string]db.User{}
	orgs := map[string]orgctx.Scope{}
	for _, name := range []string{"a", "b"} {
		sc := orgctx.Scope{Slug: name, Name: name, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember}
		must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Roles') RETURNING id, uuid", "roles-"+name+"-"+suffix).Scan(&sc.ID, &sc.UUID))
		orgs[name] = sc
		for set, perms := range map[string][]string{
			"member": {rbac.PermTenantWorkAccess}, "admin": {rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}, "none": {},
		} {
			sc.Permissions = perms
			scopes[name+"/"+set] = sc
		}
	}
	a, b := orgs["a"], orgs["b"]
	for _, name := range []string{"admin", "manager", "agent", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "roles-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "R", Status: "active"})
		must(err)
		users[name], ids[u.Uuid] = u, u.ID
		org := a.ID
		if name == "outsider" {
			org = b.ID
		}
		must(q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: org, UserID: u.ID}))
	}
	t.Cleanup(func() {
		bg := context.Background()
		for _, sc := range orgs {
			_, _ = pool.Exec(bg, "DELETE FROM outbox_events WHERE organization_id = $1", sc.ID)
			_, _ = pool.Exec(bg, "DELETE FROM activity_events WHERE organization_id = $1", sc.ID)
			_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = $1", sc.ID)
		}
		for _, u := range users {
			_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = $1", u.ID)
		}
	})
	checkAudit(t, a.ID)
	dept := func(org int64, name string) db.Department {
		t.Helper()
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org, Name: name, AiEnabled: true})
		must(err)
		return d
	}
	ops, foreign := dept(a.ID, "Operasyon"), dept(b.ID, "Yabancı")
	team, err := q.CreateTeam(ctx, db.CreateTeamParams{OrganizationID: a.ID, Name: "Ekip", Skills: []string{}})
	must(err)
	_, err = pool.Exec(ctx, "UPDATE teams SET department_id = $1 WHERE id = $2", ops.ID, team.ID)
	must(err)
	must(q.UpsertTeamMember(ctx, db.UpsertTeamMemberParams{OrganizationID: a.ID, TeamID: team.ID, UserID: users["agent"].ID, Role: "lead"}))

	access, err := authz.New(pool, q, nil, "test")
	must(err)
	project := authz.Object{Type: authz.TypeProject, ID: 700}
	must(pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return access.Write(ctx, q.WithTx(tx), a.ID, []authz.Tuple{{Object: project, Relation: authz.Parent, Subject: authz.Subject{Type: authz.TypeDepartment, ID: ops.ID}}}, nil)
	}))
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{a.ID: true}})
	work.RegisterRoleRoutes(mux, svc, handler.NewRoles(usecase.NewRoles(pool, q, access), activity.NewRecorder(q, nil)), tokens, ids, scopes)
	call := func(want int, as, org, method, path string) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/v1/work/scopes/"+path, nil)
		token, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Errorf("%s in %s: %s %s = %d, want %d: %s", as, org, method, path, rr.Code, want, rr.Body.String())
		}
		return rr.Body.Bytes()
	}
	can := func(name, relation string, want bool) {
		t.Helper()
		if ok, err := access.Check(ctx, a.ID, authz.User(users[name].ID), relation, project); err != nil || ok != want {
			t.Errorf("%s %s = %v, %v; want %v", name, relation, ok, err, want)
		}
	}
	inOps, inTeam := "department/"+ops.Uuid.String()+"/roles", "team/"+team.Uuid.String()+"/roles"
	inOrg := "organization/" + a.UUID.String() + "/roles"
	user := func(name string) string { return "/user/" + users[name].Uuid.String() }
	const put, del, get = http.MethodPut, http.MethodDelete, http.MethodGet

	// Who may give roles; the lead of the team may not.
	call(403, "manager", "a/member", put, inOps+"/manager"+user("manager"))
	call(403, "agent", "a/member", put, inTeam+"/manager"+user("agent"))
	call(403, "agent", "a/member", get, inOps)
	call(403, "admin", "a/none", put, inOps+"/manager"+user("manager"))
	call(404, "outsider", "b/admin", get, "department/"+foreign.Uuid.String()+"/roles") // module off

	// tenant.work.admin gives roles, but sees no project by that.
	call(200, "admin", "a/admin", put, inOps+"/manager"+user("manager"))
	call(200, "admin", "a/admin", put, inOps+"/manager"+user("manager"))
	can("admin", authz.CanView, false)
	can("manager", authz.CanManage, true)

	// The department manager gives roles in the department, not above it.
	call(200, "manager", "a/member", put, inTeam+"/editor/team/"+team.Uuid.String())
	call(200, "manager", "a/member", put, inOps+"/viewer/team/"+team.Uuid.String())
	call(200, "manager", "a/member", put, inOps+"/viewer/department/"+ops.Uuid.String())
	call(403, "manager", "a/member", put, inOrg+"/manager"+user("manager"))
	can("agent", authz.CanView, true)
	can("agent", authz.CanEdit, false)

	var page struct {
		Data struct {
			Items []model.RoleAssignment `json:"items"`
			Total int                    `json:"total"`
		} `json:"data"`
	}
	must(json.Unmarshal(call(200, "manager", "a/member", get, inOps+"?limit=2"), &page))
	if page.Data.Total != 3 || len(page.Data.Items) != 2 {
		t.Fatalf("page = %+v", page.Data)
	}
	if first, second := page.Data.Items[0], page.Data.Items[1]; first.Role != "manager" || first.Subject != (model.RoleSubject{Type: "user", UUID: users["manager"].Uuid, Name: "manager R", MemberCount: 1}) ||
		second.Role != "viewer" || second.Subject != (model.RoleSubject{Type: "team", UUID: team.Uuid, Name: "Ekip", MemberCount: 1}) {
		t.Errorf("items = %+v", page.Data.Items)
	}

	// Unknown and foreign records.
	call(404, "admin", "a/admin", put, inOps+"/owner"+user("agent"))
	call(404, "admin", "a/admin", put, inOps+"/viewer"+user("outsider"))
	call(404, "admin", "a/admin", put, inOps+"/viewer/department/"+foreign.Uuid.String())
	call(404, "admin", "a/admin", put, "department/"+foreign.Uuid.String()+"/roles/viewer"+user("agent"))
	call(404, "admin", "a/admin", put, "organization/"+b.UUID.String()+"/roles/viewer"+user("agent"))
	call(404, "admin", "a/admin", put, "project/"+ops.Uuid.String()+"/roles/viewer"+user("agent"))
	call(400, "admin", "a/admin", get, "team/x/roles")

	call(200, "admin", "a/admin", del, inOps+"/viewer/team/"+team.Uuid.String())
	call(200, "admin", "a/admin", del, inOps+"/viewer/team/"+team.Uuid.String())
	call(200, "admin", "a/admin", del, inOps+"/viewer/department/"+ops.Uuid.String())
	can("agent", authz.CanView, false)
	call(200, "admin", "a/admin", del, inOps+"/manager"+user("manager"))
	call(403, "manager", "a/member", get, inOps)

	// One event and one audit row per change; none for repeats and refusals.
	list := func(sql string) []string {
		t.Helper()
		rows, err := pool.Query(ctx, sql, a.ID)
		must(err)
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		must(err)
		return out
	}
	g, r := "granted", "revoked"
	want := []string{g, g, g, g, r, r, r}
	if got := list("SELECT replace(event_name, 'work.role.', '') FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.role.%' ORDER BY id"); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if got := list("SELECT replace(action, 'work.roles.', '') FROM activity_events WHERE organization_id = $1 AND action LIKE 'work.roles.%' ORDER BY id"); !slices.Equal(got, want) {
		t.Errorf("audit = %v, want %v", got, want)
	}
}
