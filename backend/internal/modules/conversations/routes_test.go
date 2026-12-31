package conversations_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
)

type loader map[uuid.UUID]int64

func (l loader) LoadPrincipal(_ *http.Request, c jwt.Claims) (authctx.Principal, error) {
	id, err := uuid.Parse(c.Subject)
	return authctx.Principal{UserID: id, UserInternal: l[id]}, err
}

// MCF-15: giving a conversation to the AI needs its own permission.
func TestHandToAIRoute(t *testing.T) {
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
	users, ids := map[string]db.User{}, loader{}
	for _, name := range []string{"owner", "agent", "light_agent"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: uuid.NewString() + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid] = u, u.ID
	}
	orgs := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	org, err := orgs.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Hand " + uuid.NewString()[:8], OwnerUserID: users["owner"].ID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM organizations WHERE id = $1", org.ID)
		for _, u := range users {
			_, _ = pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID)
		}
	})
	for _, role := range []string{"agent", "light_agent"} {
		if _, err := orgs.AddMember(ctx, org.UUID, users[role].Uuid, role); err != nil {
			t.Fatal(err)
		}
	}
	var conv uuid.UUID
	if err := pool.QueryRow(ctx, `WITH c AS (INSERT INTO contacts (organization_id) VALUES ($1) RETURNING id)
		INSERT INTO conversations (organization_id, number, channel_type, contact_id) SELECT $1, 1, 'test', id FROM c RETURNING uuid`, org.ID).Scan(&conv); err != nil {
		t.Fatal(err)
	}
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	conversations.RegisterRoutes(mux, handler.New(usecase.New(repository.New(pool, q), nil, nil), nil), tokens, ids, orgs)
	// The rule is off, so whoever may do it gets 409.
	for as, want := range map[string]int{"owner": http.StatusConflict, "agent": http.StatusConflict, "light_agent": http.StatusForbidden} {
		req := httptest.NewRequest(http.MethodPost, "/v1/tenant/conversations/"+conv.String()+"/hand-to-ai", nil)
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org.Slug)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Errorf("%s: %d %s, want %d", as, rr.Code, rr.Body.String(), want)
		}
	}
}
