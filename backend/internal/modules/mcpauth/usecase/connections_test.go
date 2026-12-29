package usecase

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/mcpauth/model"
)

// TestOrganizationConnections covers TMS-71: a member sees the connections
// and agent history of their own apps only, an admin every member's, and
// another organization nothing; revoking follows the same rule.
func TestOrganizationConnections(t *testing.T) {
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
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	q := db.New(tx)
	org := func() int64 {
		var id int64
		must(tx.QueryRow(ctx, "INSERT INTO organizations(name,slug) VALUES('MCP history',$1) RETURNING id", uuid.NewString()).Scan(&id))
		return id
	}
	a, b := org(), org()
	suffix := uuid.NewString()[:8]
	users := map[string]db.User{}
	for _, name := range []string{"ayse", "mehmet", "admin"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "history-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		must(err)
		users[name] = u
	}
	svc := New(tx, nil, issuer, nil)
	client, err := svc.Register(ctx, "203.0.113.1", model.RegisterInput{ClientName: "history " + suffix, RedirectURIs: []string{"https://client.example/cb"}})
	must(err)
	grant := func(user string, orgID int64) uuid.UUID {
		var id uuid.UUID
		must(tx.QueryRow(ctx, `INSERT INTO mcp_oauth_grants (user_id, client_id, organization_id, resource, scopes)
			VALUES ($1, $2, $3, '/mcp/business', '{mcp:read,work:read}') RETURNING uuid`, users[user].ID, client.ClientID, orgID).Scan(&id))
		return id
	}
	ayse, mehmet, ayseInB := grant("ayse", a), grant("mehmet", a), grant("ayse", b)
	// Ayşe's agent called a work tool (work audit log) and another tool
	// (activity log); the work tool is not counted twice.
	must(q.InsertWorkAuditEvent(ctx, db.InsertWorkAuditEventParams{
		OrganizationID: a, ActorType: "user", ActorID: int8Of(users["ayse"].ID), Client: "mcp", RequestID: "r1",
		Action: "work.mcp.tool_called", Resource: "work.mcp", ResourceUuid: pgtype.UUID{Bytes: ayse, Valid: true},
		Payload: []byte(`{"tool":"work_task_get","result":"ok","duration_ms":12,"arguments":{"task_uuid":"x"}}`),
	}))
	for _, tool := range []string{"work_task_get", "contacts_search"} {
		_, err := tx.Exec(ctx, `INSERT INTO activity_events (organization_id, actor_user_id, action, resource, resource_uuid, payload)
			VALUES ($1, $2, 'mcp.tool_called', 'mcp_oauth_grants', $3, jsonb_build_object('tool', $4::text, 'result', 'not_allowed', 'code', 'SCOPE_MISSING'))`,
			a, users["ayse"].ID, ayse, tool)
		must(err)
	}

	member := func(user string, orgID int64) Viewer {
		return Viewer{Actor: Actor{UserID: users[user].ID}, Org: orgID}
	}
	admin := member("admin", a)
	admin.All = true

	mine, total, err := svc.OrganizationGrants(ctx, member("ayse", a), 50, 0)
	must(err)
	if total != 1 || len(mine) != 1 || mine[0].UUID != ayse || mine[0].User.UUID != users["ayse"].Uuid {
		t.Fatalf("ayşe's connections: %d %+v", total, mine)
	}
	if all, total, err := svc.OrganizationGrants(ctx, admin, 50, 0); err != nil || total != 2 || len(all) != 2 {
		t.Fatalf("admin view: %d %+v %v", total, all, err)
	}
	if other, _, err := svc.OrganizationGrants(ctx, Viewer{Actor: Actor{UserID: users["admin"].ID}, Org: b, All: true}, 50, 0); err != nil || len(other) != 1 || other[0].UUID != ayseInB {
		t.Fatalf("organization b: %+v %v", other, err)
	}

	history, total, err := svc.GrantActivity(ctx, member("ayse", a), ayse, 50, 0)
	must(err)
	if total != 2 || len(history) != 2 {
		t.Fatalf("history: %d %+v", total, history)
	}
	sources := map[string]string{}
	for _, h := range history {
		sources[h.Tool] = h.Source
	}
	if sources["work_task_get"] != "work" || sources["contacts_search"] != "mcp" {
		t.Fatalf("sources: %v", sources)
	}
	if _, _, err := svc.GrantActivity(ctx, member("mehmet", a), ayse, 50, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mehmet reads ayşe's history: %v", err)
	}
	if _, _, err := svc.GrantActivity(ctx, Viewer{Actor: Actor{UserID: users["admin"].ID}, Org: b, All: true}, ayse, 50, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("history of a from b: %v", err)
	}
	if h, _, err := svc.GrantActivity(ctx, admin, ayse, 50, 0); err != nil || len(h) != 2 {
		t.Fatalf("admin reads ayşe's history: %+v %v", h, err)
	}

	// Revoking: a member only their own, an admin anybody's in the organization.
	if err := svc.RevokeOrganizationGrant(ctx, member("mehmet", a), ayse); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mehmet revoked ayşe's app: %v", err)
	}
	if err := svc.RevokeOrganizationGrant(ctx, Viewer{Actor: Actor{UserID: users["admin"].ID}, Org: b, All: true}, mehmet); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked from another organization: %v", err)
	}
	must(svc.RevokeOrganizationGrant(ctx, member("ayse", a), ayse))
	must(svc.RevokeOrganizationGrant(ctx, admin, mehmet))
	if left, total, err := svc.OrganizationGrants(ctx, admin, 50, 0); err != nil || total != 0 || len(left) != 0 {
		t.Fatalf("after revoking: %+v %v", left, err)
	}
	// The history of a revoked connection stays readable.
	if h, _, err := svc.GrantActivity(ctx, member("ayse", a), ayse, 50, 0); err != nil || len(h) != 2 {
		t.Fatalf("history after revoking: %+v %v", h, err)
	}
	var revoked bool
	must(tx.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM mcp_oauth_grants WHERE uuid = $1", ayseInB).Scan(&revoked))
	if revoked {
		t.Fatal("the grant of organization b was revoked")
	}
}
