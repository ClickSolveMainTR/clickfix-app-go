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
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/teams"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/teams/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/teams/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestParentMoveDoesNotOpenDepartment: teams.write alone (a supervisor) must
// not reach another department's knowledge and lead rights by putting a team
// under one of its teams (TMS-4) or straight into the department (TMS-7).
func TestParentMoveDoesNotOpenDepartment(t *testing.T) {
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
	suffix := uuid.NewString()[:8]
	users, ids := map[string]db.User{}, loader{}
	for _, name := range []string{"owner", "supervisor"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "esc-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "E", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid] = u, u.ID
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	org, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Esc " + suffix, OwnerUserID: users["owner"].ID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM outbox_events WHERE organization_id = $1", org.ID)
		_, _ = pool.Exec(bg, "DELETE FROM activity_events WHERE organization_id = $1", org.ID)
		_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = $1", org.ID)
		for _, u := range users {
			_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = $1", u.ID)
		}
	})
	if _, err := orgSvc.AddMember(ctx, org.UUID, users["supervisor"].Uuid, "supervisor"); err != nil {
		t.Fatal(err)
	}
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	teams.RegisterRoutes(mux, handler.New(usecase.New(pool, q), activity.NewRecorder(q, nil)), tokens, ids, orgSvc)
	call := func(as, method, path string, body map[string]any) (int, string) {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org.Slug)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		var env struct {
			Data struct {
				UUID string `json:"uuid"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		return rr.Code, env.Data.UUID
	}
	team := func(name string, dept pgtype.Int8) db.Team {
		t.Helper()
		tm, err := q.CreateTeam(ctx, db.CreateTeamParams{OrganizationID: org.ID, Name: name, Skills: []string{}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := q.SetTeamDepartment(ctx, db.SetTeamDepartmentParams{OrganizationID: org.ID, Uuid: tm.Uuid, DepartmentID: dept}); err != nil {
			t.Fatal(err)
		}
		return tm
	}
	dept := func(name string) (pgtype.Int8, uuid.UUID) {
		t.Helper()
		d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org.ID, Name: name, AiEnabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return pgtype.Int8{Int64: d.ID, Valid: true}, d.Uuid
	}
	secret, secretUUID := dept("Hukuk")
	own, ownUUID := dept("Destek")
	legal, support, mine := team("Hukuk ekibi", secret), team("Destek ekibi", own), team("Benim ekibim", own)
	if err := q.UpsertTeamMember(ctx, db.UpsertTeamMemberParams{OrganizationID: org.ID, TeamID: mine.ID, UserID: users["supervisor"].ID, Role: "lead"}); err != nil {
		t.Fatal(err)
	}
	reach := func() []db.ListUserDepartmentsRow {
		t.Helper()
		rows, err := q.ListUserDepartments(ctx, db.ListUserDepartmentsParams{OrganizationID: org.ID, UserID: users["supervisor"].ID})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}

	if code, _ := call("supervisor", http.MethodPatch, "/v1/tenant/teams/"+mine.Uuid.String(), map[string]any{"parent_uuid": legal.Uuid}); code != http.StatusForbidden {
		t.Errorf("move under another department's team = %d, want 403; reaches %+v", code, reach())
	}
	if code, _ := call("supervisor", http.MethodPost, "/v1/tenant/teams", map[string]any{"name": "Sızma", "parent_uuid": legal.Uuid,
		"members": []map[string]any{{"user_uuid": users["supervisor"].Uuid, "role": "lead"}}}); code != http.StatusForbidden {
		t.Errorf("create under another department's team = %d, want 403; reaches %+v", code, reach())
	}
	if code, _ := call("supervisor", http.MethodPatch, "/v1/tenant/teams/"+mine.Uuid.String(), map[string]any{"department_uuid": secretUUID}); code != http.StatusForbidden {
		t.Errorf("move into another department = %d, want 403; reaches %+v", code, reach())
	}
	if code, _ := call("supervisor", http.MethodPost, "/v1/tenant/teams", map[string]any{"name": "Sızma", "department_uuid": secretUUID,
		"members": []map[string]any{{"user_uuid": users["supervisor"].Uuid, "role": "lead"}}}); code != http.StatusForbidden {
		t.Errorf("create in another department = %d, want 403; reaches %+v", code, reach())
	}
	if rows := reach(); len(rows) != 1 || rows[0].DepartmentID != own.Int64 {
		t.Errorf("supervisor reaches %+v", rows)
	}
	// A refused create leaves nothing behind.
	if taken, err := q.TeamNameTaken(ctx, db.TeamNameTakenParams{OrganizationID: org.ID, Name: "Sızma"}); err != nil || taken {
		t.Errorf("refused create left a team: %v %v", taken, err)
	}
	// Inside their own department a supervisor still builds the tree.
	if code, _ := call("supervisor", http.MethodPost, "/v1/tenant/teams", map[string]any{"name": "Alt ekip", "parent_uuid": mine.Uuid}); code != http.StatusCreated {
		t.Errorf("create inside the own department = %d", code)
	}
	if code, _ := call("supervisor", http.MethodPatch, "/v1/tenant/teams/"+mine.Uuid.String(), map[string]any{"parent_uuid": support.Uuid}); code != http.StatusOK {
		t.Errorf("move inside the own department = %d", code)
	}
	if code, _ := call("owner", http.MethodPatch, "/v1/tenant/teams/"+mine.Uuid.String(), map[string]any{"parent_uuid": legal.Uuid}); code != http.StatusOK {
		t.Errorf("owner moves across departments = %d", code)
	}
	if code, _ := call("owner", http.MethodPatch, "/v1/tenant/teams/"+mine.Uuid.String(), map[string]any{"department_uuid": ownUUID}); code != http.StatusOK {
		t.Errorf("owner moves by department = %d", code)
	}
	// In the own department, and out of every department, a supervisor may.
	if code, _ := call("supervisor", http.MethodPost, "/v1/tenant/teams", map[string]any{"name": "Yeni ekip", "department_uuid": ownUUID}); code != http.StatusCreated {
		t.Errorf("create in the own department = %d", code)
	}
	if code, _ := call("supervisor", http.MethodPatch, "/v1/tenant/teams/"+mine.Uuid.String(), map[string]any{"department_uuid": nil}); code != http.StatusOK {
		t.Errorf("leave the department = %d", code)
	}
	// The audit log has the accepted changes and none of the refused.
	var audit string
	if err := pool.QueryRow(ctx, "SELECT string_agg(action, ',' ORDER BY id) FROM activity_events WHERE organization_id = $1 AND action LIKE 'teams.%'", org.ID).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	if audit != "teams.created,teams.updated,teams.updated,teams.updated,teams.created,teams.updated" {
		t.Errorf("audit = %s", audit)
	}
}
