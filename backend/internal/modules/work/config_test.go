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

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// configResolver is projectResolver with the real organization uuids, which
// are part of the scope routes.
type configResolver struct {
	projectResolver
	uuids map[string]uuid.UUID
}

func (s configResolver) Resolve(ctx context.Context, ref string, userID int64) (orgctx.Scope, error) {
	scope, err := s.projectResolver.Resolve(ctx, ref, userID)
	scope.UUID = s.uuids[ref]
	return scope, err
}

// TestConfig covers TMS-21 over HTTP: the sets an organization starts with,
// inheritance over three levels, saving and resetting, the rules of a set,
// access, isolation, events and audit.
func TestConfig(t *testing.T) {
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
	// admin has tenant.work.admin, lead manages the department, ali views the
	// project, outsider only uses the module.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "ali", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "conf-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "C", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Conf " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "ali", "outsider"} {
		if _, err := orgSvc.AddMember(ctx, orgUUIDs["a"], users[m].Uuid, "agent"); err != nil {
			t.Fatal(err)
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
	checkAudit(t, orgs["a"], "work.projects.created", "work.projects.member_set", "work.projects.archived")
	department := func(org, name string) db.Department {
		t.Helper()
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs[org], Name: name, AiEnabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	software, sales, foreign := department("a", "Yazılım"), department("a", "Satış"), department("b", "Yabancı")

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: software.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}
	if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil); err != nil {
		t.Fatal(err)
	}
	projects := usecase.NewProjects(pool, q, az, az)
	key, name, restricted := "MOB", "Mobil", "restricted"
	p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &name, Privacy: &restricted, OwnerDepartmentUUID: &software.Uuid})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, p.UUID, users["ali"].Uuid, model.MemberInput{Role: authz.Viewer}); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	enabled := map[int64]bool{orgs["a"]: true, orgs["b"]: true}
	work.RegisterConfigRoutes(mux, usecase.New(stubEntitlements{enabled: enabled}), handler.NewConfig(usecase.NewConfig(projects), activity.NewRecorder(q, nil)),
		tokens, ids, configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs})

	type obj = map[string]any
	send := func(as, org, method, path string, body any) *httptest.ResponseRecorder {
		raw := []byte{}
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "/v1/work"+path, bytes.NewReader(raw))
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}
	call := func(as, org, method, path string, body any, want int) model.Config {
		t.Helper()
		rr := send(as, org, method, path, body)
		if rr.Code != want {
			t.Fatalf("%s %s %s in %s = %d, want %d: %s", as, method, path, org, rr.Code, want, rr.Body)
		}
		var env struct{ Data model.Config }
		if want == http.StatusOK {
			if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
				t.Fatal(err)
			}
		}
		return env.Data
	}
	const get, put, del = http.MethodGet, http.MethodPut, http.MethodDelete
	expect := func(set model.ConfigSet, source string, version int64, names ...string) {
		t.Helper()
		got := []string{}
		for _, it := range set.Items {
			got = append(got, it.Name)
		}
		if set.Source != source || set.Version != version || !slices.Equal(got, names) {
			t.Fatalf("set = %s v%d %v, want %s v%d %v", set.Source, set.Version, got, source, version, names)
		}
	}
	status := func(name, category string) obj { return obj{"name": name, "color": "#3b82f6", "category": category} }
	body := func(version int64, items ...any) obj { return obj{"version": version, "items": items} }
	// keep is an item as the API gave it.
	keep := func(it model.ConfigItem) obj {
		return obj{"uuid": it.UUID, "name": it.Name, "color": it.Color, "category": it.Category, "is_default": it.IsDefault}
	}

	project := "/projects/" + p.UUID.String() + "/config"
	dept := "/scopes/department/" + software.Uuid.String() + "/config"
	company := "/scopes/organization/" + orgUUIDs["a"].String() + "/config"
	builtin := []string{"Yapılacak", "Devam ediyor", "İncelemede", "Bitti", "İptal"}

	// Every organization starts with the three sets; a project inherits them.
	c := call("ali", "a", get, project, nil, 200)
	expect(c.Statuses, "organization", 0, builtin...)
	expect(c.Labels, "organization", 0)
	expect(c.Priorities, "organization", 0, "Acil", "Yüksek", "Normal", "Düşük")
	if c.CanManage || *c.Statuses.Items[3].Category != "done" || !c.Priorities.Items[2].IsDefault {
		t.Fatalf("defaults = %+v", c)
	}
	expect(call("outsider", "b", get, "/scopes/organization/"+orgUUIDs["b"].String()+"/config", nil, 200).Statuses, "organization", 1, builtin...)

	// The department adds a status and its project follows.
	inDept := body(0, status("Yapılacak", "todo"), status("Test ediliyor", "in_review"), status("Bitti", "done"))
	call("ali", "a", put, dept+"/status", inDept, 403)
	call("lead", "a", put, dept+"/status", body(3, status("x", "todo"), status("y", "done")), 409)
	c = call("lead", "a", put, dept+"/status", inDept, 200)
	expect(c.Statuses, "department", 1, "Yapılacak", "Test ediliyor", "Bitti")
	expect(c.Priorities, "organization", 0, "Acil", "Yüksek", "Normal", "Düşük")
	expect(call("ali", "a", get, project, nil, 200).Statuses, "department", 0, "Yapılacak", "Test ediliyor", "Bitti")
	expect(call("ali", "a", get, "/scopes/department/"+sales.Uuid.String()+"/config", nil, 200).Statuses, "organization", 0, builtin...)

	// The project takes its own copy: later department changes pass it by.
	call("ali", "a", put, project+"/status", inDept, 403)
	call("outsider", "a", put, project+"/status", inDept, 404)
	c = call("lead", "a", put, project+"/status", body(0, status("Yapılacak", "todo"), status("Mağaza onayında", "in_review"), status("Bitti", "done")), 200)
	expect(c.Statuses, "project", 1, "Yapılacak", "Mağaza onayında", "Bitti")
	own := c.Statuses.Items
	d := call("lead", "a", get, dept, nil, 200).Statuses
	call("lead", "a", put, dept+"/status", body(1, keep(d.Items[0]), keep(d.Items[2])), 200)
	expect(call("ali", "a", get, project, nil, 200).Statuses, "project", 1, "Yapılacak", "Mağaza onayında", "Bitti")

	// A save keeps the items it names: order, names (also swapped) and colors.
	first, last := keep(own[0]), keep(own[2])
	first["name"], last["name"] = "Bitti", "Yapılacak"
	first["category"], last["category"] = "done", "todo"
	c = call("lead", "a", put, project+"/status", body(1, last, first, status("Vazgeçildi", "cancelled")), 200)
	expect(c.Statuses, "project", 2, "Yapılacak", "Bitti", "Vazgeçildi")
	if c.Statuses.Items[0].UUID != own[2].UUID || c.Statuses.Items[1].UUID != own[0].UUID {
		t.Fatalf("items lost their ids: %+v", c.Statuses.Items)
	}
	same := body(2, keep(c.Statuses.Items[0]), keep(c.Statuses.Items[1]), keep(c.Statuses.Items[2]))
	expect(call("lead", "a", put, project+"/status", same, 200).Statuses, "project", 2, "Yapılacak", "Bitti", "Vazgeçildi") // no change, no event
	call("lead", "a", put, project+"/status", body(1, keep(c.Statuses.Items[0])), 400)
	call("lead", "a", put, project+"/status", body(1, keep(c.Statuses.Items[0]), keep(c.Statuses.Items[1])), 409)

	// The rules of a set.
	long := strings.Repeat("ş", 61)
	for i, bad := range []obj{
		body(2, status("Yapılacak", "todo")),                        // no done
		body(2, status("Bitti", "done")),                            // no todo
		body(2, status("A", "todo"), status("a", "done")),           // same name
		body(2, status("A", "todo"), status("B", "finished")),       // unknown category
		body(2, status(" ", "todo"), status("B", "done")),           // no name
		body(2, status(long, "todo"), status("B", "done")),          // long name
		body(2, status("A", "todo"), obj{"name": "B", "color": ""}), // no category, no color
		body(2, status("A", "todo"), obj{"name": "B", "color": "red", "category": "done"}),
		body(2, keep(d.Items[0]), status("B", "done")), // an item of the department
		body(2, last, last, status("B", "done")),
	} {
		if rr := send("lead", "a", put, project+"/status", bad); rr.Code != 400 {
			t.Fatalf("bad set %d = %d: %s", i, rr.Code, rr.Body)
		}
	}
	call("lead", "a", put, project+"/priority", body(0, obj{"name": "Tek", "color": "#3b82f6"}), 400)
	call("lead", "a", put, project+"/label", body(0, status("Hata", "todo")), 400)
	call("lead", "a", put, project+"/milestone", body(0), 404)
	call("lead", "a", del, project+"/milestone", nil, 404)

	// The default priority moves, also to a new item.
	call("lead", "a", put, company+"/priority", body(1, obj{"name": "Tek", "color": "#3b82f6", "is_default": true}), 403)
	pr := call("admin", "a", get, company, nil, 200).Priorities
	normal, low := keep(pr.Items[2]), keep(pr.Items[3])
	normal["is_default"], low["is_default"] = false, true
	c = call("admin", "a", put, company+"/priority", body(1, low, normal), 200)
	expect(c.Priorities, "organization", 2, "Düşük", "Normal")
	low["is_default"] = false
	c = call("admin", "a", put, company+"/priority", body(2, obj{"name": "Yeni", "color": "#ABCDEF", "is_default": true}, low), 200)
	if expect(c.Priorities, "organization", 3, "Yeni", "Düşük"); !c.Priorities.Items[0].IsDefault || c.Priorities.Items[0].Color != "#abcdef" {
		t.Fatalf("priorities = %+v", c.Priorities)
	}

	// An empty label set is a choice of its own, not an inherited one.
	call("admin", "a", put, company+"/label", body(1, obj{"name": "Hata", "color": "#ef4444"}), 200)
	expect(call("ali", "a", get, project, nil, 200).Labels, "organization", 0, "Hata")
	expect(call("lead", "a", put, project+"/label", body(0), 200).Labels, "project", 1)
	expect(call("lead", "a", del, project+"/label", nil, 200).Labels, "organization", 0, "Hata")

	// Back to the department, then to the organization, which keeps its set.
	call("ali", "a", del, project+"/status", nil, 403)
	expect(call("lead", "a", del, project+"/status", nil, 200).Statuses, "department", 0, "Yapılacak", "Bitti")
	call("lead", "a", del, project+"/status", nil, 200) // no change, no event
	expect(call("lead", "a", del, dept+"/status", nil, 200).Statuses, "organization", 0, builtin...)
	call("admin", "a", del, company+"/status", nil, 409)

	// Two people customize at once: one copy is saved, the other is told.
	codes := make([]int, 6)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			codes[i] = send("lead", "a", put, project+"/status", body(0, status(fmt.Sprint("Yapılacak ", i), "todo"), status("Bitti", "done"))).Code
		})
	}
	wg.Wait()
	if slices.Sort(codes); !slices.Equal(codes, []int{200, 409, 409, 409, 409, 409}) {
		t.Fatalf("concurrent saves = %v", codes)
	}

	// Isolation: the same user through organization B.
	call("admin", "b", get, project, nil, 404)
	call("admin", "b", put, project+"/status", inDept, 404)
	call("admin", "b", get, dept, nil, 404)
	call("admin", "b", get, company, nil, 404)
	call("admin", "a", put, "/scopes/department/"+foreign.Uuid.String()+"/config/status", inDept, 404)
	call("admin", "a", get, "/scopes/team/"+software.Uuid.String()+"/config", nil, 404)
	expect(call("admin", "b", get, "/scopes/department/"+foreign.Uuid.String()+"/config", nil, 200).Priorities, "organization", 0, "Acil", "Yüksek", "Normal", "Düşük")

	// An archived project is read-only.
	if _, _, err := projects.SetArchived(ctx, orgs["a"], users["lead"].ID, p.UUID, true); err != nil {
		t.Fatal(err)
	}
	call("lead", "a", get, project, nil, 200)
	call("lead", "a", del, project+"/status", nil, 409)

	// One event and one audit entry per change; the event names the kind.
	count := func(sql string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, orgs["a"]).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const changes = 12
	if n := count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.config.updated'"); n != changes {
		t.Fatalf("events = %d, want %d", n, changes)
	}
	if n := count("SELECT count(*) FROM activity_events WHERE organization_id = $1 AND action LIKE 'work.config.%'"); n != changes {
		t.Fatalf("audit = %d, want %d", n, changes)
	}

	// Module off: 404 on every route.
	enabled[orgs["a"]] = false
	call("admin", "a", get, company, nil, 404)
}
