package departments_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments/model"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/deptscope"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// TestDepartmentMembers covers direct membership (TMS-4) over HTTP: several
// departments per person, knowledge scope, permissions, isolation, events
// and leaving the organization.
func TestDepartmentMembers(t *testing.T) {
	f := setup(t)
	orgB, err := f.orgSvc.CreateOrganization(f.ctx, orgmodel.CreateOrganizationInput{Name: "Dept B " + uuid.NewString()[:8], OwnerUserID: f.users["lead"].ID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.pool.Exec(f.ctx, "DELETE FROM organizations WHERE id = $1", orgB.ID) })
	ids := loader{}
	for _, u := range f.users {
		ids[u.Uuid] = u.ID
	}
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	departments.RegisterRoutes(mux, handler.New(f.svc, f.q, activity.NewRecorder(f.q, nil)), tokens, ids, f.orgSvc)
	call := func(as, org, method, path string, out any) int {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: f.users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if out != nil {
			env := struct {
				Data any `json:"data"`
			}{out}
			if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
				t.Fatal(err)
			}
		}
		return rr.Code
	}
	want := func(what string, got, code int) {
		t.Helper()
		if got != code {
			t.Fatalf("%s = %d, want %d", what, got, code)
		}
	}
	t.Cleanup(func() { _, _ = f.pool.Exec(f.ctx, "DELETE FROM activity_events WHERE organization_id = $1", f.org.ID) })
	base := "/v1/tenant/departments/"
	agent := f.users["agent"].Uuid.String()
	inSales, inSupport := base+f.sales.UUID.String()+"/members/"+agent, base+f.support.UUID.String()+"/members/"+agent
	events := func() (n int) {
		t.Helper()
		if err := f.pool.QueryRow(f.ctx, "SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.department.%'", f.org.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	want("agent adds", call("agent", f.org.Slug, http.MethodPut, inSupport, nil), http.StatusForbidden)
	// Two departments at once; adding twice is a no-op.
	want("add to sales", call("owner", f.org.Slug, http.MethodPut, inSales, nil), http.StatusOK)
	want("add to support", call("owner", f.org.Slug, http.MethodPut, inSupport, nil), http.StatusOK)
	want("add again", call("owner", f.org.Slug, http.MethodPut, inSupport, nil), http.StatusOK)
	if n := events(); n != 2 {
		t.Fatalf("events = %d, want 2", n)
	}
	var mine model.Memberships
	want("memberships", call("agent", f.org.Slug, http.MethodGet, "/v1/tenant/members/"+agent+"/memberships", &mine), http.StatusOK)
	if len(mine.Departments) != 2 || len(mine.Teams) != 1 || mine.Teams[0].Role != "member" {
		t.Fatalf("memberships = %+v", mine)
	}
	var page struct {
		Items []model.Member
		Total int
	}
	want("members", call("agent", f.org.Slug, http.MethodGet, base+f.support.UUID.String()+"/members", &page), http.StatusOK)
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].UUID != f.users["agent"].Uuid {
		t.Fatalf("members = %+v", page)
	}
	// Knowledge of both departments, but no lead rights.
	v := f.viewer(t, "agent", rbac.PermTenantDepartmentsRead)
	if !slices.Contains(v.Scope.Departments, f.support.ID) || !slices.Contains(v.Scope.Departments, f.sales.ID) || !v.Scope.Restrict || len(v.Leads) != 0 {
		t.Fatalf("viewer = %+v", v)
	}
	// Conversation routing and inbox visibility read team_members only.
	teamIDs, err := f.q.ListTeamIDsForUser(f.ctx, db.ListTeamIDsForUserParams{OrganizationID: f.org.ID, UserID: f.users["agent"].ID})
	if err != nil || !slices.Equal(teamIDs, []int64{f.teamSale.ID}) {
		t.Fatalf("teams of the direct member = %v %v", teamIDs, err)
	}

	// Isolation: B reaches neither A's department nor A's member.
	want("A's department through B", call("lead", orgB.Slug, http.MethodPut, inSupport, nil), http.StatusNotFound)
	want("A's members through B", call("lead", orgB.Slug, http.MethodGet, base+f.support.UUID.String()+"/members", nil), http.StatusNotFound)
	want("A's member through B", call("lead", orgB.Slug, http.MethodGet, "/v1/tenant/members/"+agent+"/memberships", nil), http.StatusNotFound)
	deptB, err := f.svc.Create(f.ctx, orgB.ID, model.Input{Name: &orgB.Name})
	if err != nil {
		t.Fatal(err)
	}
	want("A's member into B", call("lead", orgB.Slug, http.MethodPut, base+deptB.UUID.String()+"/members/"+agent, nil), http.StatusNotFound)
	var tree model.Tree
	want("B's tree", call("lead", orgB.Slug, http.MethodGet, base+"tree", &tree), http.StatusOK)
	if len(tree.Teams) != 0 || len(tree.Departments) != 1 {
		t.Fatalf("B's tree = %+v", tree)
	}

	want("remove", call("owner", f.org.Slug, http.MethodDelete, inSupport, nil), http.StatusOK)
	want("remove again", call("owner", f.org.Slug, http.MethodDelete, inSupport, nil), http.StatusNotFound)
	if n := events(); n != 3 {
		t.Fatalf("events after remove = %d, want 3", n)
	}
	// Audit log: one row per change (not for the repeated or refused calls),
	// with who did it and whom it was about, but no personal data.
	rows, err := f.pool.Query(f.ctx, `SELECT action || ' ' || resource_uuid || ' ' || payload::text FROM activity_events
		WHERE organization_id = $1 AND actor_user_id = $2 AND action LIKE 'departments.member_%' ORDER BY id`, f.org.ID, f.users["owner"].ID)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	about := ` {"user_uuid": "` + agent + `"}`
	if wantAudit := []string{
		"departments.member_added " + f.sales.UUID.String() + about,
		"departments.member_added " + f.support.UUID.String() + about,
		"departments.member_removed " + f.support.UUID.String() + about,
	}; !slices.Equal(audit, wantAudit) {
		t.Fatalf("audit = %q, want %q", audit, wantAudit)
	}
	// Leaving the organization ends the direct memberships.
	if err := f.orgSvc.RemoveMember(f.ctx, f.org.UUID, f.users["agent"].Uuid); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := f.pool.QueryRow(f.ctx, "SELECT count(*) FROM department_members WHERE organization_id = $1", f.org.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("memberships left = %d %v", left, err)
	}
}

// TestDepartmentTeamTree covers the tree route and the department form's
// team list with nested teams (TMS-4).
func TestDepartmentTeamTree(t *testing.T) {
	f := setup(t)
	parent := f.teamSup
	branch := []db.Team{f.teamSup}
	// Names sort before their parents: the tree must still list parents first.
	for _, name := range []string{"B alt", "A alt"} {
		tm, err := f.q.CreateTeam(f.ctx, db.CreateTeamParams{OrganizationID: f.org.ID, Name: name, Skills: []string{}})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.q.SetTeamParent(f.ctx, db.SetTeamParentParams{OrganizationID: f.org.ID, ID: tm.ID, ParentID: pgtype.Int8{Int64: parent.ID, Valid: true}}); err != nil {
			t.Fatal(err)
		}
		branch, parent = append(branch, tm), tm
	}
	if _, err := f.q.SetTeamDepartment(f.ctx, db.SetTeamDepartmentParams{OrganizationID: f.org.ID, Uuid: f.teamSup.Uuid, DepartmentID: pgtype.Int8{Int64: f.support.ID, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	check := func(what string, dept []*uuid.UUID, depth []int32) {
		t.Helper()
		tree, err := f.svc.Tree(f.ctx, f.org.ID)
		if err != nil {
			t.Fatal(err)
		}
		for i, tm := range branch {
			j := slices.IndexFunc(tree.Teams, func(n model.TreeTeam) bool { return n.UUID == tm.Uuid })
			n := tree.Teams[j]
			if n.Depth != depth[i] || (n.DepartmentUUID == nil) != (dept[i] == nil) || (dept[i] != nil && *n.DepartmentUUID != *dept[i]) {
				t.Fatalf("%s: %s = %+v", what, tm.Name, n)
			}
		}
	}
	teams := func(dept uuid.UUID, ids ...uuid.UUID) {
		t.Helper()
		if _, err := f.svc.Update(f.ctx, f.org.ID, dept, model.Input{TeamUUIDs: &ids}); err != nil {
			t.Fatal(err)
		}
	}
	sup, sal := &f.support.UUID, &f.sales.UUID
	check("three levels", []*uuid.UUID{sup, sup, sup}, []int32{0, 1, 2})
	// The whole branch moves together, whatever the order of the list.
	teams(f.sales.UUID, branch[2].Uuid, branch[1].Uuid, branch[0].Uuid)
	check("branch moved", []*uuid.UUID{sal, sal, sal}, []int32{0, 1, 2})
	// Adding only the top team brings its sub-teams.
	teams(f.support.UUID, branch[0].Uuid)
	check("top moved", []*uuid.UUID{sup, sup, sup}, []int32{0, 1, 2})
	// Leaving out the top team keeps the listed branch as a top-level team.
	teams(f.support.UUID, branch[1].Uuid, branch[2].Uuid)
	check("top left", []*uuid.UUID{nil, sup, sup}, []int32{0, 0, 1})
	// Leaving out a sub-team detaches it.
	teams(f.support.UUID, branch[1].Uuid)
	check("sub-team left", []*uuid.UUID{nil, sup, nil}, []int32{0, 0, 0})

	// Deleting the department keeps the branch together without a department
	// and writes one event for the branch and one for the department.
	if err := f.q.SetTeamParent(f.ctx, db.SetTeamParentParams{OrganizationID: f.org.ID, ID: branch[2].ID, ParentID: pgtype.Int8{Int64: branch[1].ID, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	teams(f.support.UUID, branch[1].Uuid, branch[2].Uuid)
	if _, err := f.pool.Exec(f.ctx, "DELETE FROM outbox_events WHERE organization_id = $1", f.org.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(f.ctx, f.org.ID, f.support.UUID, deptscope.Optional{}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(f.ctx, f.org.ID, f.support.UUID, deptscope.Optional{}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("second delete = %v", err)
	}
	check("department deleted", []*uuid.UUID{nil, nil, nil}, []int32{0, 0, 1})
	rows, err := f.pool.Query(f.ctx, `SELECT event_name || ' ' || (payload->'data'->>'entity_uuid') || ' ' || COALESCE(payload->'data'->>'changed_fields', '')
		FROM outbox_events WHERE organization_id = $1 ORDER BY id`, f.org.ID)
	if err != nil {
		t.Fatal(err)
	}
	events, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{
		"work.team.updated " + branch[1].Uuid.String() + ` ["department"]`,
		"work.department.deleted " + f.support.UUID.String() + " ",
	}; !slices.Equal(events, want) {
		t.Fatalf("delete events = %q, want %q", events, want)
	}
}
