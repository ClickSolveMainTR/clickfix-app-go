package work_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
)

// glass is the custom role fixture with the break-glass routes and two projects
// in ops. stepped is whether the step-up is done.
type glass struct {
	*customRoles
	stepped             bool
	restricted, private int64
	restrictedUUID      string
	cached              *authz.Service
}

const reason = "Proje yöneticisine ulaşılamıyor"

func newGlass(t *testing.T) *glass {
	g := &glass{customRoles: newCustomRoles(t), stepped: true}
	scopes, ids := orgResolver{}, userLoader{}
	for _, u := range g.users {
		ids[u.Uuid] = u.ID
	}
	for name, sc := range map[string]orgctx.Scope{"a": g.a, "b": g.b} {
		sc.Permissions = []string{rbac.PermTenantWorkAccess}
		scopes[name+"/member"] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkBreakGlass}
		scopes[name+"/glass"] = sc
		sc.Support = true
		scopes[name+"/support"] = sc
		sc.Support, sc.Permissions = false, []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}
		scopes[name+"/admin"] = sc
	}
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{g.a.ID: true, g.b.ID: true}})
	stepUp := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !g.stepped {
				response.StepUpRequired(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	work.RegisterBreakGlassRoutes(g.mux, svc, handler.NewBreakGlass(usecase.NewBreakGlass(g.pool, g.q), g.rec), g.token, ids, scopes, stepUp)

	for _, p := range []struct {
		key, privacy string
		id           *int64
	}{{"RE", "restricted", &g.restricted}, {"PR", "private", &g.private}} {
		out := g.as("boss", 201, "POST", "projects", obj{"name": p.key, "key": p.key, "privacy": p.privacy, "owner_department_uuid": g.ops})
		id := out["uuid"].(string)
		row, err := g.q.GetWorkProjectByUUID(context.Background(), db.GetWorkProjectByUUIDParams{OrganizationID: g.a.ID, Uuid: uuid.MustParse(id)})
		g.must(err)
		*p.id = row.ID
		if p.privacy == "restricted" {
			g.restrictedUUID = id
		}
	}
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	var err error
	g.cached, err = authz.New(g.pool, g.q, rdb, "test")
	g.must(err)
	return g
}

func (g *glass) open(user string) string {
	g.Helper()
	return g.call(201, user, "a/glass", "POST", "break-glass", obj{"reason": reason})["uuid"].(string)
}

// manages reports whether the user manages the restricted and private project,
// asked with the cache on.
func (g *glass) manages(user string) (restricted, private bool) {
	g.Helper()
	ctx := context.Background()
	ask := func(id int64) bool {
		ok, err := g.cached.Check(ctx, g.a.ID, authz.User(g.users[user].ID), authz.CanManage, authz.Object{Type: authz.TypeProject, ID: id})
		g.must(err)
		return ok
	}
	return ask(g.restricted), ask(g.private)
}

func (g *glass) expect(when, user string, want bool) {
	g.Helper()
	if restricted, private := g.manages(user); restricted != want || private {
		g.Errorf("%s: manages restricted = %v, private = %v; want %v, false", when, restricted, private, want)
	}
}

func (g *glass) exec(sql string, args ...any) {
	g.Helper()
	_, err := g.pool.Exec(context.Background(), sql, args...)
	g.must(err)
}

func (g *glass) list(sql string, args ...any) []string {
	g.Helper()
	rows, err := g.pool.Query(context.Background(), sql, args...)
	g.must(err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	g.must(err)
	return out
}

func (g *glass) sweep() {
	g.Helper()
	_, err := usecase.NewExpiry(g.pool, g.q, g.access, g.rec).Sweep(context.Background())
	g.must(err)
}

func TestBreakGlassRequest(t *testing.T) {
	g := newGlass(t)
	const path = "break-glass"
	body := obj{"reason": reason}
	g.call(403, "agent", "a/member", "POST", path, body)
	g.call(403, "agent", "a/admin", "POST", path, body) // tenant.work.admin alone is not enough
	g.call(403, "agent", "a/support", "POST", path, body)
	g.stepped = false
	if e := g.call(403, "agent", "a/glass", "POST", path, body); e["code"] != "STEP_UP_REQUIRED" {
		t.Errorf("without step-up = %v", e)
	}
	g.stepped = true
	for want, in := range map[string]obj{
		"reason too_short":         {"reason": "  kısa    "},
		"reason too_long":          {"reason": strings.Repeat("ş", 501)},
		"duration_minutes invalid": {"reason": reason, "duration_minutes": 241},
	} {
		if got := field(t, g.call(400, "agent", "a/glass", "POST", path, in)); got != want {
			t.Errorf("%v = %s, want %s", in, got, want)
		}
	}
	g.expect("refused", "agent", false)

	// Two requests at once open it once.
	svc := usecase.NewBreakGlass(g.pool, g.q)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = svc.Start(context.Background(), g.b, g.users["agent"].ID, model.BreakGlassInput{Reason: reason})
		})
	}
	wg.Wait()
	opened := 0
	for _, err := range errs {
		if err == nil {
			opened++
		} else if err != model.ErrBreakGlassActive {
			t.Errorf("concurrent start = %v", err)
		}
	}
	if opened != 1 {
		t.Errorf("opened %d times, want 1", opened)
	}
	g.expect("open in another organization", "agent", false)

	out := g.call(201, "agent", "a/glass", "POST", path, body)
	starts, _ := time.Parse(time.RFC3339, out["starts_at"].(string))
	expires, _ := time.Parse(time.RFC3339, out["expires_at"].(string))
	if out["status"] != "active" || out["reason"] != reason || expires.Sub(starts) != time.Hour {
		t.Errorf("opened = %v", out)
	}
	if e := g.call(409, "agent", "a/glass", "POST", path, body); e["code"] != "WORK_BREAK_GLASS_ACTIVE" {
		t.Errorf("second = %v", e)
	}

	// Others see and end it only with tenant.work.admin, and only in the organization.
	id := out["uuid"].(string)
	total := func(user, org string) any { return g.call(200, user, org, "GET", path, nil)["total"] }
	if own, other, admin, foreign := total("agent", "a/member"), total("sales", "a/glass"), total("sales", "a/admin"), total("sales", "b/admin"); own != 1.0 || other != 0.0 || admin != 1.0 || foreign != 1.0 {
		t.Errorf("listed: own %v, other %v, admin %v, foreign %v", own, other, admin, foreign)
	}
	g.call(404, "sales", "a/glass", "POST", path+"/"+id+"/revoke", nil)
	g.call(404, "agent", "b/admin", "POST", path+"/"+id+"/revoke", nil)
	g.expect("still open", "agent", true)
	out = g.call(200, "admin", "a/admin", "POST", path+"/"+id+"/revoke", nil)
	if by, _ := out["revoked_by"].(obj); out["status"] != "revoked" || by["uuid"] != g.users["admin"].Uuid.String() {
		t.Errorf("revoked = %v", out)
	}
	g.expect("revoked", "agent", false)
	g.call(200, "agent", "a/glass", "POST", path+"/"+id+"/revoke", nil) // nothing left to do
	g.open("agent")
}

// TestBreakGlassAccess is the done condition of TMS-13: the access ends by
// itself, and everything done with it is on record.
func TestBreakGlassAccess(t *testing.T) {
	g := newGlass(t)
	ctx := context.Background()
	g.expect("before", "agent", false)
	// A temporary role the person already has keeps its own end.
	g.exec("INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id, starts_at, expires_at) VALUES ($1, 'organization', $1, 'manager', 'user', $2, now(), now() + interval '9 days')", g.a.ID, g.users["temp"].ID)
	id, other := g.open("agent"), g.open("temp")
	g.expect("open", "agent", true)

	// A change is marked with the access; nothing permanent can be given.
	g.as("agent", 200, "PATCH", "projects/"+g.restrictedUUID, obj{"name": "Yeni ad"})
	g.as("agent", 403, "PUT", g.role("department", g.ops, "viewer", "lead"), nil)
	g.as("agent", 403, "PUT", g.role("department", g.ops, "viewer", "lead"), obj{"temporary": obj{}}) // seven days
	g.as("agent", 200, "PUT", g.role("department", g.ops, "viewer", "lead"), obj{"temporary": obj{"expires_at": time.Now().Add(30 * time.Minute)}})

	// It ends on time without the job, also in cached answers.
	var ends pgtype.Timestamptz
	g.must(g.pool.QueryRow(ctx, "UPDATE work_break_glass SET expires_at = now() + interval '1 second' WHERE uuid = $1 RETURNING expires_at", id).Scan(&ends))
	g.expect("about to end", "agent", true)
	g.must(g.pool.QueryRow(ctx, "SELECT pg_sleep(1.1)::text").Scan(new(string)))
	g.expect("ended", "agent", false)
	g.as("agent", 404, "GET", "projects/"+g.restrictedUUID, nil)
	g.as("boss", 200, "PATCH", "projects/"+g.restrictedUUID, obj{"name": "Eski ad"})
	g.sweep()
	g.sweep() // reports nothing twice
	if got := g.call(200, "agent", "a/glass", "GET", "break-glass", nil)["items"].([]any)[0].(obj)["status"]; got != "expired" {
		t.Errorf("status = %v", got)
	}

	g.call(200, "temp", "a/glass", "POST", "break-glass/"+other+"/revoke", nil)
	if n := g.list("SELECT (expires_at > now() + interval '8 days')::text FROM work_relation_tuples WHERE organization_id = $1 AND object_type = 'organization' AND subject_id = $2", g.a.ID, g.users["temp"].ID); !slices.Equal(n, []string{"true"}) {
		t.Errorf("the role the person had = %v", n)
	}

	const actions = "SELECT action FROM work_audit_events WHERE organization_id = $1 AND resource_uuid = $2 ORDER BY seq"
	if got := g.list(actions, g.a.ID, id); !slices.Equal(got, []string{"work.break_glass.started", "work.break_glass.expired"}) {
		t.Errorf("audit = %v", got)
	}
	if got := g.list(actions, g.a.ID, other); !slices.Equal(got, []string{"work.break_glass.started", "work.break_glass.revoked"}) {
		t.Errorf("audit = %v", got)
	}
	if got := g.list("SELECT event_name FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.break_glass.%' ORDER BY event_name", g.a.ID); !slices.Equal(got, []string{"work.break_glass.expired", "work.break_glass.revoked", "work.break_glass.started", "work.break_glass.started"}) {
		t.Errorf("events = %v", got)
	}
	if got := g.list("SELECT action FROM work_audit_events WHERE organization_id = $1 AND payload->>'break_glass_uuid' = $2 ORDER BY seq", g.a.ID, id); !slices.Equal(got, []string{"work.projects.updated", "work.roles.granted"}) {
		t.Errorf("marked = %v", got)
	}
	if got := g.list("SELECT action FROM work_audit_events WHERE organization_id = $1 AND (payload ? 'reason' OR payload::text LIKE '%ulaşılamıyor%')", g.a.ID); len(got) != 0 {
		t.Errorf("the reason is in the audit log: %v", got)
	}
	// The end of the fixture checks the chain and compares with activity_events.
}

// Closing the account or leaving the organization ends the access for good.
func TestBreakGlassEndsWithMember(t *testing.T) {
	g := newGlass(t)
	ctx := context.Background()
	agent, sales := g.users["agent"].ID, g.users["keeper"].ID
	g.open("agent")
	g.open("keeper")
	g.exec("UPDATE users SET status = 'disabled' WHERE id = $1", agent)
	g.exec("DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", g.a.ID, sales)
	g.expect("disabled", "agent", false)
	g.expect("removed", "keeper", false)
	g.exec("UPDATE users SET status = 'active' WHERE id = $1", agent)
	g.must(g.q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: g.a.ID, UserID: sales}))
	g.expect("enabled again", "agent", false)
	g.expect("back", "keeper", false)
	if n := g.list("SELECT u.name FROM work_break_glass b JOIN users u ON u.id = b.user_id WHERE b.organization_id = $1 AND b.expires_at <= now() AND b.expiry_recorded_at IS NULL ORDER BY u.name", g.a.ID); !slices.Equal(n, []string{"agent", "keeper"}) {
		t.Errorf("left for the expiry job = %v", n)
	}
}

// The notification goes to the members whose organization role has
// tenant.work.admin.
func TestBreakGlassRecipients(t *testing.T) {
	g := newGlass(t)
	// SCIM members are agents. boss is an admin here, sales in the other organization.
	const admin = `UPDATE organization_members SET role_id = (SELECT id FROM roles WHERE slug = 'admin' AND scope = 'tenant' AND organization_id IS NULL)
		WHERE organization_id = $1 AND user_id = $2`
	const sync = `INSERT INTO organization_member_roles (organization_id, member_id, role_id)
		SELECT organization_id, id, role_id FROM organization_members WHERE organization_id = $1 AND user_id = $2 ON CONFLICT DO NOTHING`
	for user, org := range map[string]int64{"boss": g.a.ID, "sales": g.b.ID} {
		g.exec(admin, org, g.users[user].ID)
		g.exec(sync, org, g.users[user].ID)
	}
	id := g.open("agent")
	info, err := notifications.DBLookup{Q: g.q}.BreakGlass(context.Background(), g.a.ID, uuid.MustParse(id))
	g.must(err)
	if info.UserID != g.users["agent"].ID || info.Reason != reason || info.UserName == "" || info.Timezone == "" || !slices.Equal(info.AdminIDs, []int64{g.users["boss"].ID}) {
		raw, _ := json.Marshal(info)
		t.Errorf("notice = %s", raw)
	}
	if _, err := (notifications.DBLookup{Q: g.q}).BreakGlass(context.Background(), g.b.ID, uuid.MustParse(id)); err != pgx.ErrNoRows {
		t.Errorf("in another organization = %v", err)
	}
}
