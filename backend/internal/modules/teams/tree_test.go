package teams_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/teams/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/teams/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/deptscope"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestTeamTree covers nested teams (TMS-4): unlimited depth, cycles, moves
// with the whole branch, deletes, isolation and the outbox events.
func TestTeamTree(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	q := db.New(pool)
	svc := usecase.New(pool, q)
	suffix := uuid.NewString()[:8]
	org := func(name string) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Tree') RETURNING id", name+"-"+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	orgA, orgB := org("tree-a"), org("tree-b")
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM outbox_events WHERE organization_id = ANY($1)", []int64{orgA, orgB})
		_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = ANY($1)", []int64{orgA, orgB})
	})
	department := func(name string) uuid.UUID {
		t.Helper()
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgA, Name: name, AiEnabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return d.Uuid
	}
	// The scope of a caller who manages departments; see escalation_test.go for
	// callers who do not.
	ctx = orgctx.WithScope(ctx, orgctx.Scope{ID: orgA, Permissions: []string{rbac.PermTenantDepartmentsWrite}})
	support, sales := department("Destek"), department("Satış")

	set := func(id uuid.UUID) deptscope.Optional { return deptscope.Optional{Set: true, Value: &id} }
	create := func(org int64, name string, in model.TeamInput) model.Team {
		t.Helper()
		in.Name = &name
		tm, err := svc.Create(ctx, org, in)
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		return tm
	}
	get := func(id uuid.UUID) model.Team {
		t.Helper()
		tm, err := svc.Get(ctx, orgA, id)
		if err != nil {
			t.Fatal(err)
		}
		return tm
	}
	at := func(what string, id uuid.UUID, dept, parent *uuid.UUID) {
		t.Helper()
		tm := get(id)
		if (tm.Department == nil) != (dept == nil) || (dept != nil && tm.Department.UUID != *dept) {
			t.Fatalf("%s: department = %+v", what, tm.Department)
		}
		if (tm.Parent == nil) != (parent == nil) || (parent != nil && tm.Parent.UUID != *parent) {
			t.Fatalf("%s: parent = %+v", what, tm.Parent)
		}
	}
	rejected := func(what, code string, err error) {
		t.Helper()
		var ve *usecase.ValidationError
		if !errors.As(err, &ve) || ve.Details[0].Field != "parent_uuid" || ve.Details[0].Code != code {
			t.Fatalf("%s = %v, want parent_uuid %s", what, err, code)
		}
	}
	events := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.team.%'", orgA).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Five levels; every sub-team takes its parent's department.
	names := []string{"L0", "L1", "L2", "L3", "L4"}
	branch := []model.Team{create(orgA, names[0], model.TeamInput{Department: set(support)})}
	for _, name := range names[1:] {
		branch = append(branch, create(orgA, name, model.TeamInput{Parent: set(branch[len(branch)-1].UUID)}))
	}
	at("deepest", branch[4].UUID, &support, &branch[3].UUID)
	tree, err := q.ListTeamTree(ctx, orgA)
	if err != nil || len(tree) != 5 {
		t.Fatalf("tree = %+v %v", tree, err)
	}
	for i, n := range tree {
		if n.Name != names[i] || int(n.Depth) != i {
			t.Fatalf("tree[%d] = %+v", i, n)
		}
	}
	if n := events(); n != 5 {
		t.Fatalf("events after create = %d", n)
	}

	// Rejected moves change nothing and write no event.
	other := create(orgA, "Diğer", model.TeamInput{Department: set(sales)})
	foreign := create(orgB, "Yabancı", model.TeamInput{})
	before := events()
	_, err = svc.Update(ctx, orgA, branch[0].UUID, model.TeamInput{Parent: set(branch[0].UUID)})
	rejected("own parent", "cycle", err)
	_, err = svc.Update(ctx, orgA, branch[0].UUID, model.TeamInput{Parent: set(branch[4].UUID)})
	rejected("under own sub-team", "cycle", err)
	_, err = svc.Update(ctx, orgA, branch[0].UUID, model.TeamInput{Parent: set(foreign.UUID)})
	rejected("another organization's parent", "not_found", err)
	_, err = svc.Update(ctx, orgA, branch[1].UUID, model.TeamInput{Parent: set(other.UUID), Department: set(support)})
	rejected("other department", "department_mismatch", err)
	name := "Yarım"
	_, err = svc.Create(ctx, orgA, model.TeamInput{Name: &name, Parent: set(foreign.UUID)})
	rejected("create under another organization's team", "not_found", err)
	if _, total, err := svc.List(ctx, orgA, model.ListFilter{Limit: 20, Q: name}); err != nil || total != 0 {
		t.Fatalf("rejected create left a team: %d %v", total, err)
	}
	if n := events(); n != before {
		t.Fatalf("rejected moves wrote %d events", n-before)
	}

	// A move takes the whole branch into the new parent's department.
	if _, err := svc.Update(ctx, orgA, branch[1].UUID, model.TeamInput{Parent: set(other.UUID)}); err != nil {
		t.Fatal(err)
	}
	at("moved", branch[1].UUID, &sales, &other.UUID)
	at("moved leaf", branch[4].UUID, &sales, &branch[3].UUID)
	var payload string
	if err := pool.QueryRow(ctx, "SELECT payload::text FROM outbox_events WHERE organization_id = $1 ORDER BY id DESC LIMIT 1", orgA).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, `"changed_fields": ["department", "parent"]`) || !strings.Contains(payload, branch[1].UUID.String()) || strings.Contains(payload, `"L1"`) {
		t.Fatalf("move event = %s", payload)
	}
	if n := events(); n != before+1 {
		t.Fatalf("move wrote %d events", n-before)
	}
	// The same department again (the team form always sends it) keeps the parent.
	if _, err := svc.Update(ctx, orgA, branch[2].UUID, model.TeamInput{Department: set(sales)}); err != nil {
		t.Fatal(err)
	}
	at("same department", branch[2].UUID, &sales, &branch[1].UUID)
	// Another department detaches the sub-team with its own branch.
	if _, err := svc.Update(ctx, orgA, branch[2].UUID, model.TeamInput{Department: set(support)}); err != nil {
		t.Fatal(err)
	}
	at("detached", branch[2].UUID, &support, nil)
	at("detached leaf", branch[4].UUID, &support, &branch[3].UUID)
	// null moves to the top level of the same department.
	if _, err := svc.Update(ctx, orgA, branch[4].UUID, model.TeamInput{Parent: deptscope.Optional{Set: true}}); err != nil {
		t.Fatal(err)
	}
	at("top level", branch[4].UUID, &support, nil)

	// Deleting a team keeps its sub-teams at the top level of the department.
	if err := svc.Delete(ctx, orgA, branch[2].UUID); err != nil {
		t.Fatal(err)
	}
	at("orphan", branch[3].UUID, &support, nil)

	// Create waits for the tree lock before it inserts, so a rename holding the
	// lock never waits for the new team's name (that would be a deadlock).
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if err := db.New(holder).LockTeamTree(ctx, orgA); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		sub := "Yarış"
		_, err := svc.Create(ctx, orgA, model.TeamInput{Name: &sub, Parent: set(other.UUID)})
		done <- err
	}()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		if len(done) > 0 {
			t.Fatalf("create did not wait for the tree lock: %v", <-done)
		}
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks w JOIN pg_locks h USING (locktype, classid, objid, objsubid)
			WHERE w.locktype = 'advisory' AND NOT w.granted AND h.granted AND h.pid = $1)`, int32(holder.Conn().PgConn().PID())).Scan(&waiting); err != nil { //nolint:gosec // a backend pid fits
			t.Fatal(err)
		}
	}
	if _, err := holder.Exec(ctx, "SET LOCAL lock_timeout = '2s'"); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, "UPDATE teams SET name = 'Yarış' WHERE uuid = $1", other.UUID); err != nil {
		t.Fatalf("rename while a create waits: %v", err)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	// Two opposite moves at the same time: one wins, no cycle.
	for range 5 {
		x, y := create(orgA, "X"+uuid.NewString()[:6], model.TeamInput{}), create(orgA, "Y"+uuid.NewString()[:6], model.TeamInput{})
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i, pair := range [][2]uuid.UUID{{x.UUID, y.UUID}, {y.UUID, x.UUID}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = svc.Update(ctx, orgA, pair[0], model.TeamInput{Parent: set(pair[1])})
			}()
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("concurrent moves = %v", errs)
		}
	}
}
