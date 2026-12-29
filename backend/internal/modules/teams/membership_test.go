package teams_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments"
	depthandler "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments/handler"
	deptusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments/usecase"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/teams"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/teams/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/teams/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestMembershipDoesNotOpenProjects: teams.write (a supervisor) or
// departments.write alone must not reach projects by changing who is in a team
// or department whose members have a work management role (TMS-8).
func TestMembershipDoesNotOpenProjects(t *testing.T) {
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
	users, ids := map[string]db.User{}, loader{}
	names := []string{"owner", "supervisor", "manager", "teammanager", "orgmanager", "clerk", "agent"}
	for _, name := range names {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "mem-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "M", Status: "active"})
		must(err)
		users[name], ids[u.Uuid] = u, u.ID
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	org, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Mem " + suffix, OwnerUserID: users["owner"].ID})
	must(err)
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM outbox_events WHERE organization_id = $1", org.ID)
		_, _ = pool.Exec(bg, "DELETE FROM activity_events WHERE organization_id = $1", org.ID)
		_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = $1", org.ID)
		for _, u := range users {
			_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = $1", u.ID)
		}
	})
	// The clerk has departments.write and teams.write, but not work.admin.
	var clerk int64
	must(pool.QueryRow(ctx, "INSERT INTO roles (name, slug, scope, organization_id) VALUES ('Clerk', $1, 'tenant', $2) RETURNING id", "clerk-"+suffix, org.ID).Scan(&clerk))
	_, err = pool.Exec(ctx, `INSERT INTO role_permissions (role_id, permission_id) SELECT $1, id FROM permissions
		WHERE slug IN ('tenant.departments.read', 'tenant.departments.write', 'tenant.teams.read', 'tenant.teams.write', 'tenant.work.access')`, clerk)
	must(err)
	for name, role := range map[string]string{"supervisor": "supervisor", "manager": "supervisor", "teammanager": "supervisor", "orgmanager": "supervisor", "clerk": "clerk-" + suffix, "agent": "agent"} {
		_, err := orgSvc.AddMember(ctx, org.UUID, users[name].Uuid, role)
		must(err)
	}
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	mux := http.NewServeMux()
	rec := activity.NewRecorder(q, nil)
	teams.RegisterRoutes(mux, handler.New(usecase.New(pool, q), rec), tokens, ids, orgSvc)
	departments.RegisterRoutes(mux, depthandler.New(deptusecase.New(pool, q), q, rec), tokens, ids, orgSvc)
	want := func(code int, as, what, method, path string, body map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/v1/tenant/"+path, bytes.NewReader(raw))
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org.Slug)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != code {
			t.Errorf("%s: %s = %d, want %d: %s", as, what, rr.Code, code, rr.Body.String())
		}
	}

	dept := func(name string) db.Department {
		t.Helper()
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org.ID, Name: name, AiEnabled: true})
		must(err)
		return d
	}
	team := func(name string, d *db.Department, parent *db.Team) db.Team {
		t.Helper()
		tm, err := q.CreateTeam(ctx, db.CreateTeamParams{OrganizationID: org.ID, Name: name, Skills: []string{}})
		must(err)
		if parent != nil {
			must(q.SetTeamParent(ctx, db.SetTeamParentParams{OrganizationID: org.ID, ID: tm.ID, ParentID: pgtype.Int8{Int64: parent.ID, Valid: true}}))
		}
		if d != nil {
			_, err := pool.Exec(ctx, "UPDATE teams SET department_id = $1 WHERE id = $2", d.ID, tm.ID)
			must(err)
		}
		return tm
	}
	ops, law := dept("Operasyon"), dept("Hukuk")
	projectTeam := team("Proje ekibi", &ops, nil)
	below := team("Proje alt ekibi", &ops, &projectTeam)
	plain := team("Destek ekibi", &ops, nil)
	lawTeam := team("Hukuk ekibi", &law, nil)
	mine := team("Benim ekibim", &ops, nil)
	wide := team("Geniş yetkili ekip", nil, nil)

	access, err := authz.New(pool, q, nil, "test")
	must(err)
	project := authz.Object{Type: authz.TypeProject, ID: 900}
	teamObject := func(tm db.Team) authz.Object { return authz.Object{Type: authz.TypeTeam, ID: tm.ID} }
	must(pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return access.Write(ctx, q.WithTx(tx), org.ID, []authz.Tuple{
			{Object: project, Relation: authz.Parent, Subject: authz.Subject{Type: authz.TypeDepartment, ID: ops.ID}},
			{Object: project, Relation: authz.Viewer, Subject: authz.Subject{Type: authz.TypeTeam, ID: projectTeam.ID, Relation: authz.Member}},
			{Object: project, Relation: authz.Viewer, Subject: authz.Subject{Type: authz.TypeDepartment, ID: law.ID, Relation: authz.Member}},
			// The manager manages the team and the project, the team manager
			// only the team.
			{Object: teamObject(projectTeam), Relation: authz.Manager, Subject: authz.User(users["manager"].ID)},
			{Object: project, Relation: authz.Manager, Subject: authz.User(users["manager"].ID)},
			{Object: teamObject(projectTeam), Relation: authz.Manager, Subject: authz.User(users["teammanager"].ID)},
			// A team whose members have a role on the whole organization.
			{Object: authz.Object{Type: authz.TypeOrganization, ID: org.ID}, Relation: authz.Viewer, Subject: authz.Subject{Type: authz.TypeTeam, ID: wide.ID, Relation: authz.Member}},
			{Object: teamObject(wide), Relation: authz.Manager, Subject: authz.User(users["teammanager"].ID)},
			{Object: authz.Object{Type: authz.TypeOrganization, ID: org.ID}, Relation: authz.Manager, Subject: authz.User(users["orgmanager"].ID)},
			// The supervisor manages a team of their own: moving the project
			// team under it would make it theirs.
			{Object: teamObject(mine), Relation: authz.Manager, Subject: authz.User(users["supervisor"].ID)},
		}, nil)
	}))
	lead := func(tm db.Team, name, role string) {
		t.Helper()
		must(q.UpsertTeamMember(ctx, db.UpsertTeamMemberParams{OrganizationID: org.ID, TeamID: tm.ID, UserID: users[name].ID, Role: role}))
	}
	lead(mine, "supervisor", "lead")
	sees := func(name string, want bool) {
		t.Helper()
		if ok, err := access.Check(ctx, org.ID, authz.User(users[name].ID), authz.CanView, project); err != nil || ok != want {
			t.Errorf("%s sees the project = %v, %v; want %v", name, ok, err, want)
		}
	}
	member := func(tm db.Team, name string) string {
		return "teams/" + tm.Uuid.String() + "/members/" + users[name].Uuid.String()
	}
	role := func(r string) map[string]any { return map[string]any{"role": r} }
	const no, ok = http.StatusForbidden, http.StatusOK

	want(no, "supervisor", "join the project team", http.MethodPut, member(projectTeam, "supervisor"), role("member"))
	want(no, "supervisor", "join as lead", http.MethodPut, member(projectTeam, "supervisor"), role("lead"))
	want(no, "supervisor", "join below the project team", http.MethodPut, member(below, "supervisor"), role("member"))
	want(no, "supervisor", "join a team of a department with a role", http.MethodPut, member(lawTeam, "supervisor"), role("member"))
	want(no, "supervisor", "move the project team under their own", http.MethodPatch, "teams/"+projectTeam.Uuid.String(), map[string]any{"parent_uuid": mine.Uuid})
	want(no, "supervisor", "move their team under the project team", http.MethodPatch, "teams/"+mine.Uuid.String(), map[string]any{"parent_uuid": projectTeam.Uuid})
	want(no, "supervisor", "create under the project team", http.MethodPost, "teams", map[string]any{"name": "Sızma", "parent_uuid": projectTeam.Uuid,
		"members": []map[string]any{{"user_uuid": users["supervisor"].Uuid, "role": "lead"}}})
	sees("supervisor", false)

	// departments.write is not enough either, by member or by team list.
	want(no, "clerk", "join the department", http.MethodPut, "departments/"+law.Uuid.String()+"/members/"+users["clerk"].Uuid.String(), nil)
	want(no, "clerk", "move a team in", http.MethodPatch, "departments/"+law.Uuid.String(), map[string]any{"team_uuids": []uuid.UUID{lawTeam.Uuid, plain.Uuid}})
	want(no, "clerk", "move a team in by the team", http.MethodPatch, "teams/"+plain.Uuid.String(), map[string]any{"department_uuid": law.Uuid})
	want(no, "clerk", "move the project team out", http.MethodPatch, "departments/"+ops.Uuid.String(), map[string]any{"team_uuids": []uuid.UUID{plain.Uuid, mine.Uuid}})
	want(ok, "clerk", "join a department without a role", http.MethodPut, "departments/"+ops.Uuid.String()+"/members/"+users["clerk"].Uuid.String(), nil)
	sees("clerk", false)

	// The lead of the team is not its work manager.
	lead(projectTeam, "supervisor", "lead")
	want(no, "supervisor", "a lead adds", http.MethodPut, member(projectTeam, "agent"), role("member"))
	want(ok, "supervisor", "remove a member", http.MethodDelete, member(projectTeam, "supervisor"), nil)
	sees("supervisor", false)

	// Managing the team is not enough: the team manager does not manage the
	// project, so they can neither join to get it nor hand it out.
	want(no, "teammanager", "join their own project team", http.MethodPut, member(projectTeam, "teammanager"), role("member"))
	want(no, "teammanager", "join as lead", http.MethodPut, member(projectTeam, "teammanager"), role("lead"))
	want(no, "teammanager", "add somebody else", http.MethodPut, member(projectTeam, "agent"), role("member"))
	want(no, "teammanager", "join below their project team", http.MethodPut, member(below, "teammanager"), role("member"))
	want(no, "teammanager", "create a team below", http.MethodPost, "teams", map[string]any{"name": "Sızma", "parent_uuid": projectTeam.Uuid})
	want(no, "teammanager", "join their team with an organization role", http.MethodPut, member(wide, "teammanager"), role("member"))
	sees("teammanager", false)
	// An organization role is up to the owner and tenant.work.admin.
	want(no, "orgmanager", "add to a team with an organization role", http.MethodPut, member(wide, "agent"), role("member"))
	want(ok, "orgmanager", "add to the project team", http.MethodPut, member(projectTeam, "orgmanager"), role("member"))
	want(ok, "owner", "add to a team with an organization role", http.MethodPut, member(wide, "supervisor"), role("member"))
	want(ok, "owner", "remove again", http.MethodDelete, member(wide, "supervisor"), nil)

	// Managers of the team and the project, and tenant.work.admin, may.
	want(ok, "manager", "add to the project team", http.MethodPut, member(projectTeam, "agent"), role("member"))
	sees("agent", true)
	want(no, "supervisor", "make a member lead", http.MethodPut, member(projectTeam, "agent"), role("lead"))
	want(ok, "manager", "make a member lead", http.MethodPut, member(projectTeam, "agent"), role("lead"))
	want(ok, "manager", "add below", http.MethodPut, member(below, "agent"), role("member"))
	want(no, "manager", "another department's team", http.MethodPut, member(lawTeam, "agent"), role("member"))
	want(ok, "owner", "add to the department", http.MethodPut, "departments/"+law.Uuid.String()+"/members/"+users["agent"].Uuid.String(), nil)
	want(ok, "owner", "add to the department's team", http.MethodPut, member(lawTeam, "agent"), role("member"))

	// Without a role nothing changed for the help desk, and saving a team
	// without moving it stays possible.
	want(ok, "supervisor", "join a plain team", http.MethodPut, member(plain, "supervisor"), role("lead"))
	want(ok, "supervisor", "move a plain team", http.MethodPatch, "teams/"+plain.Uuid.String(), map[string]any{"parent_uuid": mine.Uuid})
	want(ok, "supervisor", "save the project team in place", http.MethodPatch, "teams/"+projectTeam.Uuid.String(), map[string]any{"name": "Proje ekibi 2", "parent_uuid": nil})
	sees("supervisor", false)
}
