package live

import (
	"context"
	"os"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAuthorizerProjectChannelIntegration(t *testing.T) {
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

	users := map[string]db.User{}
	userIDs := make([]int64, 0, 4)
	for _, name := range []string{"admin", "viewer", "outsider", "other"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{
			Email:        "live-" + name + "-" + suffix + "@example.test",
			PasswordHash: "x",
			Name:         name,
			Surname:      "L",
			Status:       "active",
		})
		if err != nil {
			t.Fatal(err)
		}
		users[name] = u
		userIDs = append(userIDs, u.ID)
	}

	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgA, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{
		Name:        "Live A " + suffix,
		OwnerUserID: users["admin"].ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	orgB, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{
		Name:        "Live B " + suffix,
		OwnerUserID: users["admin"].ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, m := range []string{"viewer", "outsider"} {
		if _, err := orgSvc.AddMember(ctx, orgA.UUID, users[m].Uuid, "agent"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := orgSvc.AddMember(ctx, orgB.UUID, users["other"].Uuid, "agent"); err != nil {
		t.Fatal(err)
	}

	orgIDs := []int64{orgA.ID, orgB.ID}
	t.Cleanup(func() {
		for _, stmt := range []string{
			"DELETE FROM outbox_events WHERE organization_id = ANY($1)",
			"DELETE FROM activity_events WHERE organization_id = ANY($1)",
			"DELETE FROM organizations WHERE id = ANY($1)",
		} {
			if _, err := pool.Exec(ctx, stmt, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})

	dept, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{
		OrganizationID: orgA.ID,
		Name:           "Engineering",
		AiEnabled:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}

	adminCtx := authctx.WithPrincipal(ctx, authctx.Principal{UserInternal: users["admin"].ID})
	adminCtx = orgctx.WithScope(adminCtx, orgctx.Scope{
		ID:          orgA.ID,
		UUID:        orgA.UUID,
		Permissions: []string{rbac.PermTenantWorkAdmin, rbac.PermTenantWorkAccess},
	})

	if err := az.Write(ctx, q, orgA.ID, []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: dept.ID}, Relation: authz.Manager, Subject: authz.User(users["admin"].ID)}}, nil); err != nil {
		t.Fatal(err)
	}
	projUC := usecase.NewProjects(pool, q, az, az)
	key, name, privacy := "LIVE", "Private Live", "private"
	proj, err := projUC.Create(adminCtx, orgA.ID, users["admin"].ID, model.ProjectInput{
		Key:                 &key,
		Name:                &name,
		Privacy:             &privacy,
		OwnerDepartmentUUID: &dept.Uuid,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := projUC.SetMember(adminCtx, orgA.ID, users["admin"].ID, proj.UUID, users["viewer"].Uuid, model.MemberInput{Role: authz.Viewer}); err != nil {
		t.Fatal(err)
	}

	resolver := fakeResolver{
		{orgRef: orgA.UUID.String(), userID: users["viewer"].ID}:   {ID: orgA.ID, UUID: orgA.UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
		{orgRef: orgA.UUID.String(), userID: users["outsider"].ID}: {ID: orgA.ID, UUID: orgA.UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
		{orgRef: orgB.UUID.String(), userID: users["other"].ID}:    {ID: orgB.ID, UUID: orgB.UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
		{orgRef: orgB.UUID.String(), userID: users["viewer"].ID}:   {ID: orgB.ID, UUID: orgB.UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
	}

	a := Authorizer{
		Resolver: resolver,
		Queries:  q,
		Work:     usecase.New(fakeEntitlement{enabled: map[int64]bool{orgA.ID: true, orgB.ID: true}}),
		Checker:  az,
		Projects: DBProjectResolver{Queries: q},
	}

	tests := []struct {
		name     string
		userUUID uuid.UUID
		channel  string
		wantOK   bool
	}{
		{
			name:     "project viewer may subscribe",
			userUUID: users["viewer"].Uuid,
			channel:  realtime.WorkProjectChannel(orgA.UUID, proj.UUID),
			wantOK:   true,
		},
		{
			name:     "org member without project access may not subscribe",
			userUUID: users["outsider"].Uuid,
			channel:  realtime.WorkProjectChannel(orgA.UUID, proj.UUID),
			wantOK:   false,
		},
		{
			name:     "user of another organization may not subscribe to org A channel",
			userUUID: users["other"].Uuid,
			channel:  realtime.WorkProjectChannel(orgA.UUID, proj.UUID),
			wantOK:   false,
		},
		{
			name:     "viewer may not subscribe via another organization channel",
			userUUID: users["viewer"].Uuid,
			channel:  realtime.WorkProjectChannel(orgB.UUID, proj.UUID),
			wantOK:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := a.CanSubscribeChannel(ctx, tc.userUUID, false, tc.channel)
			if err != nil {
				t.Fatalf("CanSubscribeChannel error = %v", err)
			}
			if ok != tc.wantOK {
				t.Fatalf("CanSubscribeChannel = %v, want %v", ok, tc.wantOK)
			}
		})
	}
}
