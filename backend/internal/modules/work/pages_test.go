package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestPages covers TMS-38 over HTTP: who reads and writes which space, the
// tree, the history, the trash, live drafts and isolation.
func TestPages(t *testing.T) {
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
	// lead manages the department by a role, eda edits the project, ali views
	// it, dep is a direct member of the department, team one by a team, and
	// role only views the department by a role.
	names := []string{"admin", "lead", "eda", "ali", "dep", "team", "role", "out"}
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range names {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "pages-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs, orgIDs := map[string]int64{}, map[string]uuid.UUID{}, []int64{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Pages " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgIDs = append(orgIDs, o.ID)
		for _, ref := range []string{name, o.UUID.String()} {
			orgs[ref], orgUUIDs[ref] = o.ID, o.UUID
		}
	}
	t.Cleanup(func() {
		for _, stmt := range []string{"DELETE FROM outbox_events WHERE organization_id = ANY($1)", "DELETE FROM activity_events WHERE organization_id = ANY($1)", "DELETE FROM organizations WHERE id = ANY($1)"} {
			if _, err := pool.Exec(ctx, stmt, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	for _, m := range names[1:] {
		if _, err := orgSvc.AddMember(ctx, orgUUIDs["a"], users[m].Uuid, "agent"); err != nil {
			t.Fatal(err)
		}
	}
	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	dep, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec("INSERT INTO department_members (organization_id, department_id, user_id) VALUES ($1, $2, $3)", orgs["a"], dep.ID, users["dep"].ID)
	exec(`WITH g AS (INSERT INTO teams (organization_id, name, department_id) VALUES ($1, 'Ekip', $2) RETURNING id)
		INSERT INTO team_members (organization_id, team_id, user_id, role) SELECT $1, g.id, $3, 'member' FROM g`, orgs["a"], dep.ID, users["team"].ID)
	on := authz.Object{Type: authz.TypeDepartment, ID: dep.ID}
	if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{
		{Object: on, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)},
		{Object: on, Relation: authz.Viewer, Subject: authz.User(users["role"].ID)},
	}, nil); err != nil {
		t.Fatal(err)
	}
	projects := usecase.NewProjects(pool, q, az, az)
	key, private := "PAG", "private"
	p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &private, OwnerDepartmentUUID: &dep.Uuid})
	if err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]string{"eda": authz.Editor, "ali": authz.Viewer} {
		if _, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, p.UUID, users[name].Uuid, model.MemberInput{Role: role}); err != nil {
			t.Fatal(err)
		}
	}

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "test-collab-secret-0123456789abcdef"
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: true, orgs["b"]: true}})
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	cfg := config.CollabConfig{Secret: secret, WSURL: "wss://collab.example.test"}
	work.RegisterPageRoutes(mux, svc, handler.NewPages(usecase.NewPages(projects)), tokens, ids, resolver)
	work.RegisterDraftRoutes(mux, svc, handler.NewDrafts(usecase.NewDrafts(usecase.NewTasks(projects), svc, resolver, cfg), secret), tokens, ids, resolver)

	type obj = map[string]any
	const get, post, patch, del = http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete
	do := func(req *http.Request, want int, dst any) string {
		t.Helper()
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", req.Method, req.URL, rr.Code, want, rr.Body)
		}
		if dst != nil && want < 300 {
			if err := json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}); err != nil {
				t.Fatal(err)
			}
		}
		return rr.Body.String()
	}
	call := func(as, org, method, path string, body any, want int, dst any) string {
		t.Helper()
		raw := []byte{}
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "/v1/work"+path, bytes.NewReader(raw))
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org)
		return do(req, want, dst)
	}
	create := func(as string, body obj, want int) (out model.Page) {
		t.Helper()
		call(as, "a", post, "/pages", body, want, &out)
		return out
	}
	list := func(as, query string, want int) (out model.PageList) {
		t.Helper()
		call(as, "a", get, "/pages?"+query, nil, want, &out)
		return out
	}
	at := func(p model.Page) string { return "/pages/" + p.UUID.String() }
	inProject := func(title string, parent *model.Page) obj {
		out := obj{"scope": "project", "project_uuid": p.UUID, "title": title}
		if parent != nil {
			out["parent_uuid"] = parent.UUID
		}
		return out
	}
	projectQuery, departmentQuery := "scope=project&project_uuid="+p.UUID.String(), "scope=department&department_uuid="+dep.Uuid.String()

	// The wiki of a private project: editors write, viewers read, and for
	// everybody else, the department manager's own role aside, it is not there.
	root := create("eda", inProject(" Kurulum ", nil), 201)
	if root.Title != "Kurulum" || root.Version != 1 || !root.CanEdit || root.UpdatedBy == nil || root.UpdatedBy.UUID != users["eda"].Uuid || root.Project == nil || root.Project.Key != key {
		t.Fatalf("root = %+v", root)
	}
	create("ali", inProject("x", nil), 403)
	for _, as := range []string{"dep", "team", "role", "out"} {
		create(as, inProject("x", nil), 404)
		list(as, projectQuery, 404)
		call(as, "a", get, at(root), nil, 404, nil)
		call(as, "a", patch, at(root), obj{"version": 1, "title": "x"}, 404, nil)
		call(as, "a", del, at(root), nil, 404, nil)
		call(as, "a", get, at(root)+"/versions", nil, 404, nil)
		call(as, "a", get, at(root)+"/versions/1", nil, 404, nil)
		call(as, "a", post, at(root)+"/draft-session", nil, 404, nil)
	}
	if got := list("ali", projectQuery, 200); len(got.Items) != 1 || got.CanEdit {
		t.Fatalf("viewer list = %+v", got)
	}
	list("ali", projectQuery+"&deleted=true", 403)
	call("ali", "a", patch, at(root), obj{"version": 1, "title": "x"}, 403, nil)
	call("ali", "a", del, at(root), nil, 403, nil)
	call("ali", "a", post, at(root)+"/draft-session", nil, 403, nil)

	// The wiki of a department: its people write, a role that only views reads.
	var deps struct{ Items []model.PageDepartmentRef }
	for as, n := range map[string]int{"dep": 1, "team": 1, "role": 1, "lead": 1, "out": 0, "eda": 0} {
		if call(as, "a", get, "/page-departments", nil, 200, &deps); len(deps.Items) != n {
			t.Fatalf("%s reads %+v", as, deps.Items)
		}
		deps.Items = nil
	}
	rules := create("team", obj{"scope": "department", "department_uuid": dep.Uuid, "title": "Kurallar"}, 201)
	call("dep", "a", patch, at(rules), obj{"version": 1, "body": "Yeni"}, 200, nil)
	call("lead", "a", patch, at(rules), obj{"version": 2, "body": "Daha yeni"}, 200, nil)
	call("role", "a", get, at(rules), nil, 200, nil)
	call("role", "a", patch, at(rules), obj{"version": 3, "body": "x"}, 403, nil)
	call("out", "a", get, at(rules), nil, 404, nil)
	list("out", departmentQuery, 404)
	if got := list("dep", departmentQuery, 200); len(got.Items) != 1 || !got.CanEdit {
		t.Fatalf("department list = %+v", got)
	}

	// A note is its owner's alone, also for the owner of the organization, and
	// leaves no record.
	records := func() int {
		return count("SELECT (SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND resource = 'work.page') + (SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.page.%')", orgs["a"])
	}
	before := records()
	note := create("eda", obj{"scope": "personal", "title": "Notum", "body": "özel"}, 201)
	for _, as := range []string{"admin", "lead", "ali"} {
		call(as, "a", get, at(note), nil, 404, nil)
		call(as, "a", del, at(note), nil, 404, nil)
		if got := list(as, "scope=personal", 200); len(got.Items) != 0 {
			t.Fatalf("%s sees %+v", as, got.Items)
		}
	}
	call("eda", "a", patch, at(note), obj{"version": 1, "body": "daha özel"}, 200, nil)
	var session model.DraftSession
	if call("eda", "a", post, at(note)+"/draft-session", nil, 200, &session); session.Enabled {
		t.Fatal("a note is written alone")
	}
	call("eda", "a", del, at(note), nil, 200, nil)
	call("eda", "a", post, at(note)+"/restore", nil, 200, nil)
	if records() != before {
		t.Fatal("a note was recorded")
	}

	// Bad input.
	create("eda", obj{"scope": "x", "title": "x"}, 400)
	create("eda", obj{"scope": "project", "title": "x"}, 400)
	create("eda", inProject("  ", nil), 400)
	create("eda", inProject(strings.Repeat("ş", 201), nil), 400)
	create("eda", inProject("x", &note), 400) // another space
	call("eda", "a", patch, at(root), obj{"title": "x"}, 400, nil)
	call("eda", "a", patch, at(root), obj{"version": 1, "body": strings.Repeat("ş", 100001)}, 400, nil)
	call("eda", "a", patch, at(root), obj{"version": 9, "title": "x"}, 409, nil)

	// The tree.
	win := create("eda", inProject("Windows", &root), 201)
	mac := create("eda", inProject("Mac", &root), 201)
	deep := create("eda", inProject("Derin", &win), 201)
	if deep.ParentUUID == nil || *deep.ParentUUID != win.UUID {
		t.Fatalf("parent = %v", deep.ParentUUID)
	}
	call("eda", "a", patch, at(root), obj{"parent_uuid": deep.UUID}, 400, nil)
	call("eda", "a", patch, at(root), obj{"parent_uuid": root.UUID}, 400, nil)
	var moved model.Page
	call("eda", "a", patch, at(win), obj{"parent_uuid": mac.UUID}, 200, &moved)
	if *moved.ParentUUID != mac.UUID || moved.Version != 1 {
		t.Fatalf("moved = %+v", moved)
	}
	last := deep // level 4
	for i := 5; i <= 8; i++ {
		last = create("eda", inProject("L"+strconv.Itoa(i), &last), 201)
	}
	create("eda", inProject("L9", &last), 400)
	other := create("eda", inProject("Başka", nil), 201)
	call("eda", "a", patch, at(mac), obj{"parent_uuid": other.UUID}, 200, nil)
	call("eda", "a", patch, at(other), obj{"parent_uuid": root.UUID}, 400, nil) // nine levels
	call("eda", "a", patch, at(mac), obj{"parent_uuid": nil}, 200, nil)

	// The history: every text stays, and an old one comes back as a new one.
	call("eda", "a", patch, at(root), obj{"version": 1, "title": "Kurulum", "body": "bir"}, 200, nil)
	call("lead", "a", patch, at(root), obj{"version": 2, "title": "Kurulum 2", "body": "iki"}, 200, nil)
	call("lead", "a", patch, at(root), obj{"version": 3, "body": "iki"}, 200, nil) // nothing new
	var history struct {
		Items []model.PageVersion
		Total int64
	}
	call("ali", "a", get, at(root)+"/versions", nil, 200, &history)
	if history.Total != 3 || len(history.Items) != 3 || history.Items[0].Version != 3 || history.Items[0].SavedBy.UUID != users["lead"].Uuid {
		t.Fatalf("history = %+v", history)
	}
	var old model.PageVersionDetail
	if call("ali", "a", get, at(root)+"/versions/2", nil, 200, &old); old.Body != "bir" || old.Title != "Kurulum" {
		t.Fatalf("version 2 = %+v", old)
	}
	call("ali", "a", get, at(root)+"/versions/9", nil, 404, nil)
	call("ali", "a", get, at(root)+"/versions/x", nil, 400, nil)
	call("ali", "a", post, at(root)+"/versions/2/restore", obj{"version": 3}, 403, nil)
	call("eda", "a", post, at(root)+"/versions/2/restore", obj{"version": 2}, 409, nil)
	call("eda", "a", post, at(root)+"/versions/2/restore", obj{}, 400, nil)
	var back model.Page
	call("eda", "a", post, at(root)+"/versions/2/restore", obj{"version": 3}, 200, &back)
	if back.Version != 4 || back.Body != "bir" || back.Title != "Kurulum" {
		t.Fatalf("restored = %+v", back)
	}
	call("eda", "a", get, at(root)+"/versions", nil, 200, &history)
	if history.Total != 4 || history.Items[0].RestoredFrom == nil || *history.Items[0].RestoredFrom != 2 {
		t.Fatalf("history = %+v", history)
	}
	if call("ali", "a", get, at(root)+"/versions/3", nil, 200, &old); old.Body != "iki" {
		t.Fatalf("version 3 = %+v", old)
	}

	// Live drafts of a wiki page.
	call("eda", "a", post, at(mac)+"/draft-session", nil, 200, &session)
	document := "page:" + orgUUIDs["a"].String() + ":" + mac.UUID.String()
	if !session.Enabled || session.Document != document {
		t.Fatalf("session = %+v", session)
	}
	service := func(method, path string, body []byte, want int, dst any) string {
		t.Helper()
		req := httptest.NewRequest(method, "/v1/internal/work/drafts/"+path, bytes.NewReader(body))
		req.Header.Set("X-Collab-Key", secret)
		return do(req, want, dst)
	}
	raw, _ := json.Marshal(obj{"document": document, "token": session.Token})
	var who model.DraftPerson
	if service(post, "authorize", raw, 200, &who); who.UUID != users["eda"].Uuid {
		t.Fatalf("who = %+v", who)
	}
	raw, _ = json.Marshal(obj{"document": document, "people": []uuid.UUID{users["eda"].Uuid, users["ali"].Uuid, users["out"].Uuid}})
	var still struct{ People []uuid.UUID }
	if service(post, "still-allowed", raw, 200, &still); len(still.People) != 1 || still.People[0] != users["eda"].Uuid {
		t.Fatalf("still allowed = %v", still.People)
	}
	raw, _ = json.Marshal(obj{"document": "page:" + orgUUIDs["a"].String() + ":" + note.UUID.String(), "people": []uuid.UUID{users["eda"].Uuid}})
	if service(post, "still-allowed", raw, 200, &still); len(still.People) != 0 {
		t.Fatal("a note has no live draft")
	}
	service(get, "state?document="+document, nil, 204, nil)
	service(http.MethodPut, "state?document="+document, []byte("abc"), 204, nil)
	if got := service(get, "state?document="+document, nil, 200, nil); got != "abc" {
		t.Fatalf("state = %q", got)
	}

	// The trash: a branch goes and comes back together.
	call("eda", "a", del, at(win), nil, 200, nil) // win, deep and four more
	call("eda", "a", del, at(mac), nil, 200, nil)
	call("eda", "a", get, at(deep), nil, 404, nil)
	call("eda", "a", get, at(mac)+"/versions", nil, 404, nil)
	service(http.MethodPut, "state?document="+document, []byte("x"), 404, nil)
	if n := count("SELECT count(*) FROM work_page_drafts WHERE organization_id = $1", orgs["a"]); n != 0 {
		t.Fatalf("%d drafts left", n)
	}
	if got := list("eda", projectQuery, 200); len(got.Items) != 2 {
		t.Fatalf("left = %+v", got.Items)
	}
	trash := list("lead", projectQuery+"&deleted=true", 200)
	if len(trash.Items) != 2 || trash.Items[0].Title != "Mac" || trash.Items[0].PageCount != 1 || trash.Items[1].PageCount != 6 || trash.Items[1].DeletedAt == nil {
		t.Fatalf("trash = %+v", trash.Items)
	}
	call("ali", "a", post, at(win)+"/restore", nil, 403, nil)
	call("out", "a", post, at(win)+"/restore", nil, 404, nil)
	call("eda", "a", post, at(deep)+"/restore", nil, 404, nil) // only with win
	call("eda", "a", post, at(root)+"/restore", nil, 404, nil) // not deleted
	call("eda", "a", post, at(win)+"/restore", nil, 200, &back)
	if back.ParentUUID != nil {
		t.Fatalf("its parent is still gone: %+v", back)
	}
	call("eda", "a", get, at(last), nil, 200, nil)
	call("eda", "a", post, at(mac)+"/restore", nil, 200, nil)

	// Another organization sees nothing, and an archived project is read-only.
	call("admin", "b", get, at(root), nil, 404, nil)
	call("admin", "b", get, "/pages?"+projectQuery, nil, 404, nil)
	call("admin", "b", get, "/pages?"+departmentQuery, nil, 404, nil)
	call("admin", "b", patch, at(root), obj{"version": 4, "title": "x"}, 404, nil)
	call("admin", "b", post, "/pages", inProject("x", nil), 404, nil)
	exec("UPDATE work_projects SET archived_at = now() WHERE uuid = $1", p.UUID)
	call("eda", "a", patch, at(root), obj{"version": 4, "title": "x"}, 409, nil)
	create("eda", inProject("x", nil), 409)
	if call("eda", "a", get, at(root), nil, 200, &back); back.CanEdit {
		t.Fatal("archived project is read-only")
	}

	// A department with a wiki stays; its trash alone does not keep it.
	exec("UPDATE work_projects SET archived_at = NULL WHERE uuid = $1", p.UUID)
	if _, err := pool.Exec(ctx, "DELETE FROM departments WHERE id = $1", dep.ID); err == nil {
		t.Fatal("the department was deleted with its wiki")
	}
	call("dep", "a", del, at(rules), nil, 200, nil)
	if err := q.DropWorkDepartmentPageTrash(ctx, db.DropWorkDepartmentPageTrashParams{OrganizationID: orgs["a"], DepartmentID: dep.ID}); err != nil {
		t.Fatal(err)
	}
	if n := count("SELECT count(*) FROM work_pages WHERE department_id = $1", dep.ID); n != 0 {
		t.Fatalf("%d pages left", n)
	}

	// Notes go with the membership.
	exec("DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", orgs["a"], users["eda"].ID)
	if n := count("SELECT count(*) FROM work_pages WHERE uuid = $1", note.UUID); n != 0 {
		t.Fatal("the note outlived the membership")
	}
}
