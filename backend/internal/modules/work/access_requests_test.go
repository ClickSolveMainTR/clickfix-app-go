package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ratelimit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// TestAccessRequests covers TMS-62 over HTTP, with the access cache on: asking
// without learning anything, who decides, what an approval gives and when it
// ends, renewals, two decisions at once, who is told, events and audit.
func TestAccessRequests(t *testing.T) {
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
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		must(err)
	}
	list := func(sql string, args ...any) []string {
		t.Helper()
		rows, err := pool.Query(ctx, sql, args...)
		must(err)
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		must(err)
		return out
	}

	suffix := uuid.NewString()[:8]
	scopes, ids, users, orgs := orgResolver{}, userLoader{}, map[string]db.User{}, map[string]orgctx.Scope{}
	for _, name := range []string{"a", "b"} {
		sc := orgctx.Scope{Slug: name, Name: name, Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember, Permissions: []string{rbac.PermTenantWorkAccess}}
		must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Talep') RETURNING id, uuid", "req-"+name+"-"+suffix).Scan(&sc.ID, &sc.UUID))
		orgs[name], scopes[name] = sc, sc
	}
	a, b := orgs["a"].ID, orgs["b"].ID
	// boss owns the organization, head manages the department, lead the
	// projects. ayse, can and eda ask; stranger is not a member.
	for _, name := range []string{"boss", "head", "lead", "ayse", "can", "eda", "stranger"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "req-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		must(err)
		users[name], ids[u.Uuid] = u, u.ID
		if name != "stranger" {
			must(q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: a, UserID: u.ID}))
			must(q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: b, UserID: u.ID}))
		}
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
	checkAudit(t, a)
	exec(`DELETE FROM organization_member_roles WHERE organization_id = $1`, a)
	exec(`INSERT INTO organization_member_roles (organization_id, member_id, role_id)
	      SELECT om.organization_id, om.id, r.id FROM organization_members om
	      JOIN roles r ON r.scope = 'tenant' AND r.organization_id IS NULL AND r.slug = CASE WHEN om.user_id = $2 THEN 'owner' ELSE 'admin' END
	      WHERE om.organization_id = $1`, a, users["boss"].ID)

	cache := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	access, err := authz.New(pool, q, rdb, "test")
	must(err)
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{a: true, b: true}})
	rec := activity.NewRecorder(q, nil)
	projects := usecase.NewProjects(pool, q, access, access)
	work.RegisterProjectRoutes(mux, svc, handler.NewProjects(projects, rec), tokens, ids, scopes)
	work.RegisterAccessRequestRoutes(mux, svc, handler.NewAccessRequests(usecase.NewAccessRequests(projects, ratelimit.New(rdb, "test")), rec), tokens, ids, scopes)

	type obj = map[string]any
	send := func(as, org, method, path string, body any) (int, obj) {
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
		var env struct{ Data, Error obj }
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		if env.Error != nil {
			return rr.Code, env.Error
		}
		return rr.Code, env.Data
	}
	callIn := func(org string, want int, as, method, path string, body any) obj {
		t.Helper()
		code, out := send(as, org, method, path, body)
		if code != want {
			t.Fatalf("%s in %s: %s %s %v = %d, want %d: %v", as, org, method, path, body, code, want, out)
		}
		return out
	}
	call := func(want int, as, method, path string, body any) obj {
		t.Helper()
		return callIn("a", want, as, method, path, body)
	}
	const get, post, put, patch = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch
	const reason, refusal = "Hata ayıklamam gerekiyor", "Başka ekip bakıyor"
	ask := func(role string, days int) obj { return obj{"role": role, "reason": reason, "duration_days": days} }
	at := func(project string) string { return "projects/" + project + "/access-requests" }
	id := func(r obj) string { return "access-requests/" + r["uuid"].(string) }
	code := func(want string, e obj) {
		t.Helper()
		if e["code"] != want {
			t.Errorf("error = %v, want %s", e, want)
		}
	}
	total := func(as, query string) int {
		t.Helper()
		return int(call(200, as, get, "access-requests?"+query, nil)["total"].(float64))
	}

	grant := func(org int64, name string, object authz.Object) {
		t.Helper()
		must(access.Write(ctx, q, org, []authz.Tuple{{Object: object, Relation: authz.Manager, Subject: authz.User(users[name].ID)}}, nil))
	}
	dept := func(org int64) db.Department {
		t.Helper()
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org, Name: "Yazılım", AiEnabled: true})
		must(err)
		grant(org, "head", authz.Object{Type: authz.TypeDepartment, ID: d.ID})
		return d
	}
	deptA, deptB := dept(a), dept(b)
	create := func(org string, d db.Department, key, privacy string) string {
		t.Helper()
		return callIn(org, 201, "head", post, "projects", obj{"key": key, "name": "Proje " + key, "owner_department_uuid": d.Uuid, "privacy": privacy})["uuid"].(string)
	}
	open, secret, old, shared := create("a", deptA, "OPEN", "restricted"), create("a", deptA, "SECRET", "restricted"), create("a", deptA, "OLD", "restricted"), create("a", deptA, "SHARED", "internal")
	foreign, unknown := create("b", deptB, "FOREIGN", "restricted"), uuid.NewString()
	members := func(project, name, role string, temporary any) {
		t.Helper()
		call(200, "head", put, "projects/"+project+"/members/"+users[name].Uuid.String(), obj{"role": role, "temporary": temporary})
	}
	for _, p := range []string{open, secret} {
		members(p, "lead", "manager", nil)
	}
	call(200, "lead", patch, "projects/"+secret, obj{"privacy": "private"})
	call(200, "lead", http.MethodDelete, "projects/"+secret+"/members/"+users["head"].Uuid.String(), nil)
	call(200, "head", post, "projects/"+old+"/archive", nil)

	// What is asked for is checked first.
	for _, body := range []obj{
		ask("manager", 7), ask("x", 7), ask("viewer", 0), ask("viewer", 31),
		{"role": "viewer", "reason": "kısa"}, {"role": "viewer", "reason": strings.Repeat("a", 501)}, {"role": "viewer"},
	} {
		call(400, "ayse", post, at(open), body)
	}
	call(400, "ayse", post, at("x"), ask("viewer", 7))
	call(403, "stranger", post, at(open), ask("viewer", 7))

	// Somebody who cannot see the project learns nothing: a restricted, private,
	// archived, foreign or unknown one gives the same answers.
	shape := func(r obj) string {
		out := obj{}
		for k, v := range r {
			if k != "uuid" && k != "project_uuid" && k != "created_at" {
				out[k] = v
			}
		}
		return fmt.Sprint(out)
	}
	hidden := []string{open, secret, old, foreign, unknown}
	requests, first := map[string]obj{}, ""
	for _, p := range hidden {
		r := call(201, "ayse", post, at(p), obj{"role": "editor", "reason": " " + reason + " "})
		if requests[p] = r; first == "" {
			first = shape(r)
		}
		if shape(r) != first || r["project_uuid"] != p || r["project"] != nil || r["status"] != "pending" || r["duration_days"] != float64(7) || r["reason"] != reason {
			t.Errorf("request = %v, want like %s", r, first)
		}
		code("WORK_ACCESS_REQUEST_PENDING", call(409, "ayse", post, at(p), ask("viewer", 1)))
	}
	for _, r := range call(200, "ayse", get, "access-requests", nil)["items"].([]any) {
		if shape(r.(obj)) != first {
			t.Errorf("listed = %v, want like %s", r, first)
		}
	}
	if n := total("ayse", "box=mine&status=pending"); n != len(hidden) {
		t.Errorf("own requests = %d", n)
	}
	call(400, "ayse", get, "access-requests?box=x", nil)
	call(400, "ayse", get, "access-requests?status=x", nil)

	// Who decides: head reaches the department's projects, not the private one.
	for name, want := range map[string]int{"boss": 3, "lead": 2, "head": 2, "can": 0, "ayse": 0} {
		if n := total(name, "box=to_decide"); n != want {
			t.Errorf("%s may decide on %d, want %d", name, n, want)
		}
	}
	call(404, "head", post, id(requests[secret])+"/approve", nil)
	call(404, "can", post, id(requests[open])+"/approve", nil)
	call(404, "can", post, id(requests[open])+"/cancel", nil)
	members(open, "eda", "editor", nil)
	call(404, "eda", post, id(requests[open])+"/reject", obj{"reason": refusal})
	callIn("b", 404, "head", post, id(requests[open])+"/approve", nil)
	for _, p := range []string{open, unknown} { // one's own request: the same for both
		call(403, "ayse", post, id(requests[p])+"/approve", nil)
	}
	call(404, "boss", post, id(requests[unknown])+"/approve", nil)
	code("PROJECT_ARCHIVED", call(409, "head", post, id(requests[old])+"/approve", nil))

	// A temporary manager gives nothing beyond their own end.
	members(open, "can", "manager", obj{"expires_at": time.Now().Add(72 * time.Hour)})
	call(403, "can", post, id(requests[open])+"/approve", nil)
	call(400, "lead", post, id(requests[open])+"/approve", obj{"role": "manager"})
	call(400, "lead", post, id(requests[open])+"/approve", obj{"duration_days": 31})
	call(404, "ayse", get, "projects/"+open, nil)
	r := call(200, "can", post, id(requests[open])+"/approve", obj{"role": "viewer", "duration_days": 2})
	if r["status"] != "approved" || r["granted_role"] != "viewer" || r["role"] != "editor" || r["project"].(obj)["key"] != "OPEN" {
		t.Errorf("approved = %v", r)
	}
	ends := func(r obj) time.Time {
		t.Helper()
		e, err := time.Parse(time.RFC3339Nano, r["expires_at"].(string))
		must(err)
		return e
	}
	lasts := func(r obj, days int) {
		t.Helper()
		if d := time.Until(ends(r)) - time.Duration(days)*24*time.Hour; d > time.Minute || d < -time.Minute {
			t.Errorf("ends %s, want in %d days", ends(r), days)
		}
	}
	lasts(r, 2)
	if p := call(200, "ayse", get, "projects/"+open, nil); p["can_edit"] != false {
		t.Errorf("project = %v", p)
	}
	code("WORK_ACCESS_REQUEST_DECIDED", call(409, "lead", post, id(requests[open])+"/reject", obj{"reason": refusal}))
	code("WORK_ACCESS_REQUEST_DECIDED", call(409, "ayse", post, id(requests[open])+"/cancel", nil))
	call(404, "ayse", get, "projects/"+secret, nil)

	// Renewal: the same role or a higher one; it never shortens or lowers.
	raise := call(201, "ayse", post, at(open), ask("editor", 1))
	call(400, "lead", post, id(raise)+"/approve", nil)
	lasts(call(200, "lead", post, id(raise)+"/approve", obj{"duration_days": 5}), 5)
	if p := call(200, "ayse", get, "projects/"+open, nil); p["can_edit"] != true {
		t.Errorf("raised = %v", p)
	}
	code("WORK_ACCESS_ALREADY_HELD", call(409, "ayse", post, at(open), ask("viewer", 7)))
	renew := call(201, "ayse", post, at(open), ask("editor", 30))
	call(400, "lead", post, id(renew)+"/approve", obj{"role": "viewer"})
	lasts(call(200, "lead", post, id(renew)+"/approve", nil), 30)
	code("WORK_ACCESS_ALREADY_HELD", call(409, "eda", post, at(open), ask("editor", 7)))
	code("WORK_ACCESS_ALREADY_HELD", call(409, "ayse", post, at(shared), ask("viewer", 7)))
	members(shared, "eda", "viewer", nil)
	code("WORK_ACCESS_PERMANENT", call(409, "eda", post, at(shared), ask("editor", 7)))
	if r := call(201, "ayse", post, at(shared), ask("editor", 7)); r["project"].(obj)["key"] != "SHARED" {
		t.Errorf("on a visible project = %v", r)
	}

	// Temporary access from the department can be extended on the project, but
	// not asked for again while it lasts long enough.
	_, err = access.Grant(ctx, q, a, authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: deptA.ID}, Relation: authz.Viewer, Subject: authz.User(users["can"].ID)},
		authz.Window{StartsAt: time.Now().Add(-time.Hour), ExpiresAt: time.Now().Add(48 * time.Hour)})
	must(err)
	solo := create("a", deptA, "SOLO", "restricted")
	code("WORK_ACCESS_ALREADY_HELD", call(409, "can", post, at(solo), ask("viewer", 1)))
	call(200, "head", post, id(call(201, "can", post, at(solo), ask("viewer", 7)))+"/approve", nil)

	// Rejecting needs a reason, which the person reads; a new request is open to
	// them. Taking one back ends it.
	call(400, "lead", post, id(requests[secret])+"/reject", obj{"reason": " "})
	call(200, "lead", post, id(requests[secret])+"/reject", obj{"reason": refusal})
	for _, x := range call(200, "ayse", get, "access-requests?status=rejected", nil)["items"].([]any) {
		if r := x.(obj); r["decision_reason"] != refusal || r["project"] != nil {
			t.Errorf("rejected = %v", r)
		}
	}
	again := call(201, "ayse", post, at(secret), ask("viewer", 7))
	call(200, "ayse", post, id(again)+"/cancel", nil)
	code("WORK_ACCESS_REQUEST_DECIDED", call(409, "lead", post, id(again)+"/approve", nil))

	// Two managers decide at once: one of them is late.
	race := call(201, "can", post, at(secret), ask("viewer", 7))
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i, as := range []string{"lead", "boss"} {
		wg.Go(func() { codes[i], _ = send(as, "a", post, id(race)+"/approve", nil) })
	}
	wg.Wait()
	if slices.Sort(codes); !slices.Equal(codes, []int{200, 409}) {
		t.Errorf("two decisions = %v", codes)
	}

	// Nobody decides for a closed account.
	exec("UPDATE users SET status = 'disabled' WHERE id = $1", users["ayse"].ID)
	if n := total("head", "box=to_decide&status=pending"); n != 0 {
		t.Errorf("requests of a closed account = %d", n)
	}
	exec("UPDATE users SET status = 'active' WHERE id = $1", users["ayse"].ID)

	// The nearest people who can decide are told.
	facts := usecase.TaskFacts{Queries: q, Checker: access}
	told := func(request obj, want ...string) {
		t.Helper()
		info, ok, err := facts.AccessRequest(ctx, a, uuid.MustParse(request["uuid"].(string)))
		must(err)
		got := []string{}
		for name, u := range users {
			if slices.Contains(info.DeciderIDs, u.ID) {
				got = append(got, name)
			}
		}
		slices.Sort(got)
		if ok != (len(want) > 0) || !slices.Equal(got, append([]string{}, want...)) {
			t.Errorf("told = %v (%v), want %v", got, ok, want)
		}
	}
	told(requests[unknown])
	told(requests[old])
	// The decision on an archived project is still told to who asked.
	call(200, "head", post, id(requests[old])+"/reject", obj{"reason": refusal})
	if info, ok, err := facts.AccessRequest(ctx, a, uuid.MustParse(requests[old]["uuid"].(string))); err != nil || !ok || info.UserID != users["ayse"].ID {
		t.Errorf("rejected on an archived project = %+v, %v, %v", info, ok, err)
	}
	toOpen := call(201, "ayse", post, at(open), ask("editor", 30))
	exec("DELETE FROM work_relation_tuples WHERE organization_id = $1 AND subject_id = $2 AND object_type = 'project'", a, users["can"].ID)
	pid := func(p string) (id int64) {
		must(pool.QueryRow(ctx, "SELECT id FROM work_projects WHERE uuid = $1", p).Scan(&id))
		return id
	}
	drop := func(p string, names ...string) {
		for _, name := range names {
			exec("DELETE FROM work_relation_tuples WHERE organization_id = $1 AND object_type = 'project' AND object_id = $2 AND relation = 'manager' AND subject_id = $3", a, pid(p), users[name].ID)
		}
	}
	drop(open, "head")
	told(toOpen, "lead")
	drop(open, "lead")
	told(toOpen, "head")
	toSecret := call(201, "ayse", post, at(secret), ask("viewer", 7))
	drop(secret, "lead")
	told(toSecret, "boss")

	// The end: no access before the cleanup, and the cleanup takes the row.
	call(200, "boss", post, id(toOpen)+"/approve", obj{"duration_days": 30})
	call(200, "ayse", get, "projects/"+open, nil)
	for _, table := range []string{"work_relation_tuples", "work_project_members"} {
		exec("UPDATE "+table+" SET starts_at = now() - interval '2 days', expires_at = now() - interval '1 second' WHERE organization_id = $1 AND expires_at IS NOT NULL", a)
	}
	call(404, "ayse", get, "projects/"+open, nil)
	_, err = usecase.NewExpiry(pool, q, access, rec).Sweep(ctx)
	must(err)
	if left := list("SELECT role FROM work_project_members WHERE organization_id = $1 AND user_id = $2", a, users["ayse"].ID); len(left) != 0 {
		t.Errorf("left = %v", left)
	}

	// Every step has an event and an audit entry, none with a reason.
	count := map[string]int{}
	for _, table := range []string{"outbox_events", "work_audit_events", "activity_events"} {
		for _, row := range list("SELECT row_to_json(x)::text FROM "+table+" x WHERE organization_id = $1", a) {
			if strings.Contains(row, reason) || strings.Contains(row, refusal) {
				t.Errorf("%s has a reason: %s", table, row)
			}
			for _, action := range []string{"created", "approved", "rejected", "cancelled"} {
				if strings.Contains(row, `"work.access_request.`+action+`"`) || strings.Contains(row, `"work.access_requests.`+action+`"`) {
					count[table+" "+action]++
				}
			}
		}
	}
	for _, action := range []string{"created", "approved", "rejected", "cancelled"} {
		n := count["outbox_events "+action]
		if n == 0 || count["work_audit_events "+action] != n || count["activity_events "+action] != n {
			t.Errorf("%s: %v", action, count)
		}
	}

	// Leaving the organization takes the requests along.
	exec("DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", a, users["ayse"].ID)
	if left := list("SELECT status FROM work_access_requests WHERE organization_id = $1 AND user_id = $2", a, users["ayse"].ID); len(left) != 0 {
		t.Errorf("requests after leaving = %v", left)
	}

	// Asking is limited per person.
	limited := false
	for range 25 {
		c, _ := send("eda", "a", post, at(uuid.NewString()), ask("viewer", 7))
		limited = limited || c == http.StatusTooManyRequests
	}
	if !limited {
		t.Error("asking has no limit")
	}
}
