package usecase_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	attachmentsrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/repository"
	attachmentsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/gitdriver"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/crypto"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/storage"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/live"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type testEntitlement struct{ orgID int64 }

func (e testEntitlement) Require(_ context.Context, orgID int64, feature string) error {
	if feature == model.Feature && orgID == e.orgID {
		return nil
	}
	return &entitlement.Error{Code: entitlement.CodeFeatureRequired, Feature: feature}
}

func (e testEntitlement) CheckLimit(context.Context, int64, string, int64, int64) (entitlement.Decision, error) {
	return entitlement.Decision{}, nil
}

func (e testEntitlement) RequireWritable(context.Context, int64) error { return nil }

type testResolver map[int64]orgctx.Scope

func (r testResolver) Resolve(_ context.Context, _ string, userID int64) (orgctx.Scope, error) {
	s, ok := r[userID]
	if !ok {
		return orgctx.Scope{}, orgctx.ErrNotMember
	}
	return s, nil
}

func TestWorkChannelsIntegration(t *testing.T) {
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
	for _, name := range []string{"admin", "submember", "parentmember", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{
			Email:        "ch-" + name + "-" + suffix + "@example.test",
			PasswordHash: "x",
			Name:         name,
			Surname:      "C",
			Status:       "active",
		})
		if err != nil {
			t.Fatal(err)
		}
		users[name] = u
		userIDs = append(userIDs, u.ID)
	}

	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	org, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{
		Name:        "Channels " + suffix,
		OwnerUserID: users["admin"].ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"submember", "parentmember", "outsider"} {
		if _, err := orgSvc.AddMember(ctx, org.UUID, users[name].Uuid, "agent"); err != nil {
			t.Fatal(err)
		}
	}

	t.Cleanup(func() {
		for _, stmt := range []string{
			"DELETE FROM outbox_events WHERE organization_id = $1",
			"DELETE FROM activity_events WHERE organization_id = $1",
			"DELETE FROM organizations WHERE id = $1",
		} {
			if _, err := pool.Exec(ctx, stmt, org.ID); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})

	dept, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{
		OrganizationID: org.ID,
		Name:           "Engineering",
		AiEnabled:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	parentTeam, err := q.CreateTeam(ctx, db.CreateTeamParams{
		OrganizationID: org.ID,
		Name:           "Platform",
		Skills:         []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.SetTeamDepartment(ctx, db.SetTeamDepartmentParams{
		OrganizationID: org.ID,
		Uuid:           parentTeam.Uuid,
		DepartmentID:   pgtype.Int8{Int64: dept.ID, Valid: true},
	}); err != nil {
		t.Fatal(err)
	}

	subTeam, err := q.CreateTeam(ctx, db.CreateTeamParams{
		OrganizationID: org.ID,
		Name:           "API",
		Skills:         []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.SetTeamDepartment(ctx, db.SetTeamDepartmentParams{
		OrganizationID: org.ID,
		Uuid:           subTeam.Uuid,
		DepartmentID:   pgtype.Int8{Int64: dept.ID, Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := q.SetTeamParent(ctx, db.SetTeamParentParams{
		OrganizationID: org.ID,
		ID:             subTeam.ID,
		ParentID:       pgtype.Int8{Int64: parentTeam.ID, Valid: true},
	}); err != nil {
		t.Fatal(err)
	}

	if err := q.UpsertTeamMember(ctx, db.UpsertTeamMemberParams{
		OrganizationID: org.ID,
		TeamID:         subTeam.ID,
		UserID:         users["submember"].ID,
		Role:           "member",
	}); err != nil {
		t.Fatal(err)
	}
	if err := q.UpsertTeamMember(ctx, db.UpsertTeamMemberParams{
		OrganizationID: org.ID,
		TeamID:         parentTeam.ID,
		UserID:         users["parentmember"].ID,
		Role:           "member",
	}); err != nil {
		t.Fatal(err)
	}

	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}

	adminCtx := authctx.WithPrincipal(ctx, authctx.Principal{UserInternal: users["admin"].ID})
	adminCtx = orgctx.WithScope(adminCtx, orgctx.Scope{
		ID:          org.ID,
		UUID:        org.UUID,
		Permissions: []string{rbac.PermTenantWorkAdmin, rbac.PermTenantWorkAccess},
	})

	if err := az.Write(ctx, q, org.ID, []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: dept.ID}, Relation: authz.Manager, Subject: authz.User(users["admin"].ID)}}, nil); err != nil {
		t.Fatal(err)
	}
	projUC := usecase.NewProjects(pool, q, az, az)
	key, name, privacy := "CHAN", "Private Chat", "private"
	proj, err := projUC.Create(adminCtx, org.ID, users["admin"].ID, model.ProjectInput{
		Key:                 &key,
		Name:                &name,
		Privacy:             &privacy,
		OwnerDepartmentUUID: &dept.Uuid,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := projUC.SetMember(adminCtx, org.ID, users["admin"].ID, proj.UUID, users["submember"].Uuid, model.MemberInput{Role: authz.Viewer}); err != nil {
		t.Fatal(err)
	}

	chUC := usecase.NewChannels(pool, q, az)

	// 0. Available scopes before channels are opened.
	availSub, err := chUC.ListAvailable(ctx, org.ID, users["submember"].ID)
	if err != nil {
		t.Fatalf("ListAvailable submember: %v", err)
	}
	if len(availSub) != 3 {
		t.Fatalf("ListAvailable submember = %+v, want 3 scopes (dept, subTeam, proj)", availSub)
	}
	for _, a := range availSub {
		if a.UUID == parentTeam.Uuid {
			t.Fatalf("submember should not see parentTeam in available scopes")
		}
	}
	availOut, err := chUC.ListAvailable(ctx, org.ID, users["outsider"].ID)
	if err != nil || len(availOut) != 0 {
		t.Fatalf("ListAvailable outsider = (%+v, %v), want empty", availOut, err)
	}

	// 1. Sub-team member can open sub-team, department, and project channels,
	//    but NOT parent team channel.
	subCh, created, err := chUC.Open(ctx, org.ID, users["submember"].ID, model.OpenChannelInput{Scope: "team", UUID: subTeam.Uuid})
	if err != nil || !created {
		t.Fatalf("Open sub-team: ch=%+v created=%v err=%v", subCh, created, err)
	}
	// Idempotent open returns created=false and same UUID.
	subCh2, created2, err := chUC.Open(ctx, org.ID, users["submember"].ID, model.OpenChannelInput{Scope: "team", UUID: subTeam.Uuid})
	if err != nil || created2 || subCh2.UUID != subCh.UUID {
		t.Fatalf("Open idempotent: ch=%+v created=%v err=%v", subCh2, created2, err)
	}
	deptCh, _, err := chUC.Open(ctx, org.ID, users["submember"].ID, model.OpenChannelInput{Scope: "department", UUID: dept.Uuid})
	if err != nil {
		t.Fatalf("Open dept by sub-team member: %v", err)
	}
	if _, _, err := chUC.Open(ctx, org.ID, users["submember"].ID, model.OpenChannelInput{Scope: "team", UUID: parentTeam.Uuid}); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("sub-team member opening parent team channel = %v, want ErrChannelNotFound", err)
	}
	parentCh, _, err := chUC.Open(ctx, org.ID, users["parentmember"].ID, model.OpenChannelInput{Scope: "team", UUID: parentTeam.Uuid})
	if err != nil {
		t.Fatalf("Open parent team: %v", err)
	}
	if _, _, err := chUC.Open(ctx, org.ID, users["parentmember"].ID, model.OpenChannelInput{Scope: "team", UUID: subTeam.Uuid}); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("parent team member opening sub-team channel = %v, want ErrChannelNotFound", err)
	}
	projCh, _, err := chUC.Open(ctx, org.ID, users["submember"].ID, model.OpenChannelInput{Scope: "project", UUID: proj.UUID})
	if err != nil {
		t.Fatalf("Open project by viewer: %v", err)
	}
	availAfter, err := chUC.ListAvailable(ctx, org.ID, users["submember"].ID)
	if err != nil || len(availAfter) != 0 {
		t.Fatalf("ListAvailable submember after opening all = (%+v, %v), want empty", availAfter, err)
	}

	// 2. Non-member cannot list, open, read, post, edit, delete, or subscribe.
	outsiderID := users["outsider"].ID
	outsiderList, outsiderTotal, err := chUC.List(ctx, org.ID, outsiderID, 20, 0)
	if err != nil || outsiderTotal != 0 || len(outsiderList) != 0 {
		t.Fatalf("outsider List = (%d, %d, %v), want empty", len(outsiderList), outsiderTotal, err)
	}
	for _, sc := range []model.OpenChannelInput{
		{Scope: "department", UUID: dept.Uuid},
		{Scope: "team", UUID: subTeam.Uuid},
		{Scope: "project", UUID: proj.UUID},
	} {
		if _, _, err := chUC.Open(ctx, org.ID, outsiderID, sc); !errors.Is(err, model.ErrChannelNotFound) {
			t.Fatalf("outsider Open(%s) = %v, want ErrChannelNotFound", sc.Scope, err)
		}
	}
	if _, _, err := chUC.ListMessages(ctx, org.ID, outsiderID, subCh.UUID, 20, 0); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("outsider ListMessages = %v, want ErrChannelNotFound", err)
	}
	if err := chUC.MarkRead(ctx, org.ID, outsiderID, subCh.UUID); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("outsider MarkRead = %v, want ErrChannelNotFound", err)
	}
	if _, err := chUC.PostMessage(ctx, org.ID, outsiderID, subCh.UUID, model.PostChannelMessageInput{Body: "hi", ClientID: uuid.New()}); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("outsider PostMessage = %v, want ErrChannelNotFound", err)
	}

	// 3. Post, idempotency, edit/delete only own, deleted body never returned, mark read.
	clientID := uuid.New()
	msg, err := chUC.PostMessage(ctx, org.ID, users["submember"].ID, deptCh.UUID, model.PostChannelMessageInput{
		Body:     "hello dept",
		ClientID: clientID,
	})
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	msgReplay, err := chUC.PostMessage(ctx, org.ID, users["submember"].ID, deptCh.UUID, model.PostChannelMessageInput{
		Body:     "hello dept",
		ClientID: clientID,
	})
	if err != nil || msgReplay.UUID != msg.UUID {
		t.Fatalf("PostMessage idempotent: msg=%+v err=%v", msgReplay, err)
	}

	// Unread count for sender (submember) is 0; for parentmember on deptCh it is 1 before MarkRead, 0 after.
	subList, _, err := chUC.List(ctx, org.ID, users["submember"].ID, 20, 0)
	if err != nil {
		t.Fatalf("submember List: %v", err)
	}
	for _, c := range subList {
		if c.UUID == deptCh.UUID && c.Unread != 0 {
			t.Fatalf("sender deptCh unread = %d, want 0", c.Unread)
		}
	}
	pmList, _, err := chUC.List(ctx, org.ID, users["parentmember"].ID, 20, 0)
	if err != nil {
		t.Fatalf("parentmember List: %v", err)
	}
	var foundDept bool
	for _, c := range pmList {
		if c.UUID == deptCh.UUID {
			foundDept = true
			if c.Unread != 1 {
				t.Fatalf("deptCh unread = %d, want 1", c.Unread)
			}
		}
		if c.UUID == subCh.UUID || c.UUID == projCh.UUID {
			t.Fatalf("parentmember should not see subCh or projCh, got %+v", c)
		}
	}
	if !foundDept {
		t.Fatalf("parentmember did not see deptCh")
	}
	if err := chUC.MarkRead(ctx, org.ID, users["parentmember"].ID, deptCh.UUID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}

	// Another member cannot edit or delete someone else's message.
	if _, err := chUC.EditMessage(ctx, org.ID, users["parentmember"].ID, deptCh.UUID, msg.UUID, model.EditChannelMessageInput{Body: "hijack"}); !errors.Is(err, model.ErrMessageForbidden) {
		t.Fatalf("other member EditMessage = %v, want ErrMessageForbidden", err)
	}
	if err := chUC.DeleteMessage(ctx, org.ID, users["parentmember"].ID, deptCh.UUID, msg.UUID); !errors.Is(err, model.ErrMessageForbidden) {
		t.Fatalf("other member DeleteMessage = %v, want ErrMessageForbidden", err)
	}
	// Outsider still gets ErrChannelNotFound on edit/delete.
	if _, err := chUC.EditMessage(ctx, org.ID, outsiderID, deptCh.UUID, msg.UUID, model.EditChannelMessageInput{Body: "hijack"}); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("outsider EditMessage = %v, want ErrChannelNotFound", err)
	}
	if err := chUC.DeleteMessage(ctx, org.ID, outsiderID, deptCh.UUID, msg.UUID); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("outsider DeleteMessage = %v, want ErrChannelNotFound", err)
	}

	// Author edits, then deletes; body is cleared and never returned afterwards.
	edited, err := chUC.EditMessage(ctx, org.ID, users["submember"].ID, deptCh.UUID, msg.UUID, model.EditChannelMessageInput{Body: "updated secret"})
	if err != nil || edited.Body != "updated secret" || edited.EditedAt == nil {
		t.Fatalf("EditMessage: %+v err=%v", edited, err)
	}
	if err := chUC.DeleteMessage(ctx, org.ID, users["submember"].ID, deptCh.UUID, msg.UUID); err != nil {
		t.Fatalf("DeleteMessage: %v", err)
	}
	msgs, total, err := chUC.ListMessages(ctx, org.ID, users["submember"].ID, deptCh.UUID, 20, 0)
	if err != nil || total != 0 || len(msgs) != 0 {
		t.Fatalf("ListMessages after delete = (%d, %d, %v), want empty", len(msgs), total, err)
	}
	var rawBody string
	if err := pool.QueryRow(ctx, "SELECT body FROM internal_messages WHERE uuid = $1", msg.UUID).Scan(&rawBody); err != nil {
		t.Fatal(err)
	}
	if rawBody != "" {
		t.Fatalf("deleted message raw body = %q, want empty", rawBody)
	}

	// 3b. Tamper-evident audit records (TMS-11): created (no duplicate on idempotent open),
	//     message_created, message_updated, message_deleted; no mark-read; no message text or names.
	auditRows, err := pool.Query(ctx, `
		SELECT action, resource, resource_uuid, payload::text
		FROM work_audit_events
		WHERE organization_id = $1 AND resource = $2
		ORDER BY seq ASC
	`, org.ID, model.ChannelResource)
	if err != nil {
		t.Fatalf("query work_audit_events: %v", err)
	}
	defer auditRows.Close()

	actionCounts := map[string]int{}
	for auditRows.Next() {
		var action, resource string
		var resUUID pgtype.UUID
		var payload string
		if err := auditRows.Scan(&action, &resource, &resUUID, &payload); err != nil {
			t.Fatalf("scan work_audit_events: %v", err)
		}
		if resource != model.ChannelResource {
			t.Fatalf("audit resource = %q, want %q", resource, model.ChannelResource)
		}
		if !resUUID.Valid || uuid.UUID(resUUID.Bytes) == uuid.Nil {
			t.Fatalf("audit resource_uuid invalid for action %q", action)
		}
		for _, forbidden := range []string{"hello dept", "updated secret", "hijack", "Engineering", "Platform", "API", "Private Chat"} {
			if strings.Contains(payload, forbidden) {
				t.Fatalf("audit payload for %q leaked %q: %s", action, forbidden, payload)
			}
		}
		switch action {
		case "work.channels.message_created", "work.channels.message_updated", "work.channels.message_deleted":
			if uuid.UUID(resUUID.Bytes) != deptCh.UUID {
				t.Fatalf("audit %q resource_uuid = %s, want %s", action, uuid.UUID(resUUID.Bytes), deptCh.UUID)
			}
			if !strings.Contains(payload, msg.UUID.String()) {
				t.Fatalf("audit %q payload missing message_uuid %s: %s", action, msg.UUID, payload)
			}
		}
		actionCounts[action]++
	}
	if err := auditRows.Err(); err != nil {
		t.Fatalf("iterate work_audit_events: %v", err)
	}
	if actionCounts["work.channels.created"] != 4 {
		t.Fatalf("work.channels.created count = %d, want 4", actionCounts["work.channels.created"])
	}
	for _, act := range []string{
		"work.channels.message_created",
		"work.channels.message_updated",
		"work.channels.message_deleted",
	} {
		if actionCounts[act] == 0 {
			t.Fatalf("missing audit rows for %q", act)
		}
	}
	if len(actionCounts) != 4 {
		t.Fatalf("unexpected audit actions: %+v", actionCounts)
	}

	// Git repository links (TMS-54): only a delivery signed with the secret
	// shown once is taken.
	box, err := crypto.NewSecretBox("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	gitUC := usecase.NewGit(projUC, usecase.New(stubEntitlements{enabled: map[int64]bool{org.ID: true}}), box)
	if _, err := gitUC.Link(ctx, org.ID, users["submember"].ID, proj.UUID, model.GitRepositoryInput{Repository: "acme/app"}); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("viewer links a repository = %v, want forbidden", err)
	}
	linked54, err := gitUC.Link(adminCtx, org.ID, users["admin"].ID, proj.UUID, model.GitRepositoryInput{Repository: "https://github.com/acme/app.git"})
	if err != nil || linked54.Repository != "acme/app" || linked54.WebhookSecret == "" {
		t.Fatalf("link = (%+v, %v)", linked54, err)
	}
	if _, err := gitUC.Link(adminCtx, org.ID, users["admin"].ID, proj.UUID, model.GitRepositoryInput{Repository: "Acme/App"}); !errors.Is(err, model.ErrGitRepositoryTaken) {
		t.Fatalf("link twice = %v, want taken", err)
	}
	delivery := []byte(`{"repository":{"full_name":"acme/app"}}`)
	headers := func(secret string) http.Header {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(delivery)
		h := http.Header{}
		h.Set("X-GitHub-Event", "ping")
		if secret != "" {
			h.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
		return h
	}
	for _, secret := range []string{"", "wrong"} {
		if err := gitUC.Receive(ctx, linked54.UUID, headers(secret), delivery); !errors.Is(err, gitdriver.ErrSignature) {
			t.Fatalf("delivery signed with %q = %v, want ErrSignature", secret, err)
		}
	}
	if err := gitUC.Receive(ctx, linked54.UUID, headers(linked54.WebhookSecret), delivery); err != nil {
		t.Fatalf("signed delivery: %v", err)
	}
	repos, err := gitUC.List(adminCtx, org.ID, users["admin"].ID, proj.UUID)
	if err != nil || len(repos) != 1 || repos[0].LastDeliveryAt == nil {
		t.Fatalf("repositories = (%+v, %v)", repos, err)
	}
	// TMS-57: monitors of an environment.
	kind, envName := "prod", "Canlı"
	environment, err := projUC.CreateEnvironment(adminCtx, org.ID, users["admin"].ID, proj.UUID, model.EnvironmentInput{Kind: &kind, Name: &envName})
	if err != nil {
		t.Fatalf("environment: %v", err)
	}
	kuma := model.EnvironmentMonitorInput{Provider: model.MonitorUptimeKuma, Name: " Web "}
	link, err := projUC.LinkMonitor(adminCtx, org.ID, users["admin"].ID, proj.UUID, environment.UUID, kuma, false)
	if err != nil || link.Name != "Web" || link.Environment != environment.UUID || link.Up != nil {
		t.Fatalf("link monitor = (%+v, %v)", link, err)
	}
	if _, err := projUC.LinkMonitor(adminCtx, org.ID, users["admin"].ID, proj.UUID, environment.UUID, kuma, false); !errors.Is(err, model.ErrMonitorTaken) {
		t.Fatalf("second link = %v, want taken", err)
	}
	own := model.EnvironmentMonitorInput{Provider: model.MonitorClickFix, MonitorUUID: &link.UUID}
	if _, err := projUC.LinkMonitor(adminCtx, org.ID, users["admin"].ID, proj.UUID, environment.UUID, own, false); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("link without the monitor permission = %v, want forbidden", err)
	}
	if _, err := projUC.LinkMonitor(adminCtx, org.ID, users["admin"].ID, proj.UUID, environment.UUID, own, true); !errors.Is(err, model.ErrMonitorNotFound) {
		t.Fatalf("link of an unknown monitor = %v, want not found", err)
	}
	// TMS-58: Uptime Kuma reports an outage of the linked monitor.
	uptime := usecase.NewUptime(projUC, usecase.New(stubEntitlements{enabled: map[int64]bool{org.ID: true}}))
	hook, err := uptime.CreateWebhook(adminCtx, org.ID, users["admin"].ID, proj.UUID)
	if err != nil {
		t.Fatalf("uptime webhook: %v", err)
	}
	beat := func(status int, at string) []byte {
		return []byte(fmt.Sprintf(`{"heartbeat":{"status":%d,"time":"%s","msg":"m"},"monitor":{"name":"web"}}`, status, at))
	}
	if err := uptime.Receive(ctx, hook.UUID, "wrong", beat(0, "2026-12-29 10:00:00")); !errors.Is(err, model.ErrUptimeSignature) {
		t.Fatalf("wrong secret = %v", err)
	}
	for _, body := range [][]byte{beat(1, "2026-12-29 09:00:00"), beat(0, "2026-12-29 10:00:00"), beat(0, "2026-12-29 10:01:00"), beat(1, "2026-12-29 09:30:00")} {
		if err := uptime.Receive(ctx, hook.UUID, hook.Secret, body); err != nil {
			t.Fatalf("receive: %v", err)
		}
	}
	state, err := projUC.Monitors(adminCtx, org.ID, users["admin"].ID, proj.UUID)
	if err != nil || len(state) != 1 || state[0].Up == nil || *state[0].Up {
		t.Fatalf("monitor after outage = (%+v, %v), want down", state, err)
	}
	history, err := uptime.Events(adminCtx, org.ID, users["admin"].ID, proj.UUID)
	if err != nil || len(history) != 2 || history[0].Up {
		t.Fatalf("history = (%+v, %v), want up then down", history, err)
	}
	var downs int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = $2", org.ID, events.WorkMonitorDown).Scan(&downs); err != nil || downs != 1 {
		t.Fatalf("down events = (%d, %v), want 1", downs, err)
	}
	if err := projUC.UnlinkMonitor(adminCtx, org.ID, users["admin"].ID, proj.UUID, link.UUID); err != nil {
		t.Fatalf("unlink monitor: %v", err)
	}
	if left, err := projUC.Monitors(adminCtx, org.ID, users["admin"].ID, proj.UUID); err != nil || len(left) != 0 {
		t.Fatalf("monitors after unlink = (%+v, %v)", left, err)
	}

	// TMS-56: linking the first repository adds three editable rules.
	rules, err := usecase.NewAutomations(usecase.NewTasks(projUC)).List(adminCtx, org.ID, users["admin"].ID, "project", proj.UUID)
	if err != nil || len(rules) != 3 || rules[0].Trigger != model.TriggerExternal {
		t.Fatalf("git rules = (%+v, %v), want three", rules, err)
	}

	// TMS-55: codes of the project link branch, commit and pull request.
	taskTitle := "Git işi"
	gitTask, err := usecase.NewTasks(projUC).Create(adminCtx, org.ID, users["admin"].ID, proj.UUID, model.TaskInput{Title: &taskTitle})
	if err != nil {
		t.Fatal(err)
	}
	deliver := func(event, body string) {
		t.Helper()
		mac := hmac.New(sha256.New, []byte(linked54.WebhookSecret))
		mac.Write([]byte(body))
		h := http.Header{}
		h.Set("X-GitHub-Event", event)
		h.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		if err := gitUC.Receive(ctx, linked54.UUID, h, []byte(body)); err != nil {
			t.Fatalf("%s delivery: %v", event, err)
		}
	}
	code := strings.ToLower(gitTask.Code)
	push := `{"repository":{"full_name":"acme/app"},"ref":"refs/heads/` + code + `-fix","commits":[{"id":"abc","message":"` + gitTask.Code + `: fix"},{"id":"def","message":"OTHER-1 and ` + gitTask.Code + `9"}]}`
	pull := func(title, at string) string {
		return `{"repository":{"full_name":"acme/app"},"pull_request":{"number":7,"title":"` + title + `","state":"open","updated_at":"` + at + `","head":{"ref":"x"}}}`
	}
	deliver("push", push)
	deliver("push", push) // a repeated delivery adds nothing
	deliver("pull_request", pull(gitTask.Code+" ready", "2026-12-28T10:00:00Z"))
	links := func() []model.TaskGitLink {
		t.Helper()
		out, err := usecase.NewTasks(projUC).GitLinks(adminCtx, org.ID, users["admin"].ID, gitTask.UUID)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := links(); len(got) != 3 {
		t.Fatalf("git links = %+v, want branch, commit and pull request", got)
	}
	if _, err := usecase.NewTasks(projUC).GitLinks(ctx, org.ID, outsiderID, gitTask.UUID); err == nil {
		t.Fatal("outsider reads git links")
	}
	deliver("pull_request", pull("no code", "2026-12-28T09:00:00Z")) // older: ignored
	if got := links(); len(got) != 3 {
		t.Fatalf("after an older delivery = %+v", got)
	}
	deliver("pull_request", pull("no code", "2026-12-28T11:00:00Z"))
	if got := links(); len(got) != 2 {
		t.Fatalf("after the code left the pull request = %+v", got)
	}
	// TMS-56: a merged pull request moves the task to done through the rules.
	runner := usecase.NewAutomationRunner(usecase.NewAutomations(usecase.NewTasks(projUC)), usecase.New(stubEntitlements{enabled: map[int64]bool{org.ID: true}}), nil)
	var last int64
	if err := pool.QueryRow(ctx, "SELECT COALESCE(max(id), 0) FROM outbox_events").Scan(&last); err != nil {
		t.Fatal(err)
	}
	deliver("pull_request", `{"repository":{"full_name":"acme/app"},"pull_request":{"number":8,"title":"`+gitTask.Code+`","state":"closed","merged":true,"updated_at":"2026-12-28T12:00:00Z","head":{"ref":"x"}}}`)
	var eventName string
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT event_name, payload FROM outbox_events WHERE id > $1 AND organization_id = $2 AND event_name = $3`,
		last, org.ID, events.WorkTaskExternal).Scan(&eventName, &raw); err != nil {
		t.Fatalf("external event: %v", err)
	}
	ev, err := outbox.UnmarshalEnvelope(eventName, raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Handle(ctx, ev); err != nil {
		t.Fatalf("run rules: %v", err)
	}
	var category string
	if err := pool.QueryRow(ctx, `SELECT i.category FROM work_tasks t JOIN work_config_items i ON i.id = t.status_id WHERE t.uuid = $1`, gitTask.UUID).Scan(&category); err != nil || category != model.CategoryDone {
		t.Fatalf("status after merge = (%q, %v), want done", category, err)
	}
	if err := gitUC.Unlink(adminCtx, org.ID, users["admin"].ID, proj.UUID, linked54.UUID); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if err := gitUC.Receive(ctx, linked54.UUID, headers(linked54.WebhookSecret), delivery); !errors.Is(err, gitdriver.ErrSignature) {
		t.Fatalf("delivery after unlink = %v, want ErrSignature", err)
	}

	// 4. Team chat queries never expose work channels.
	tcCount, err := q.ChatCountThreads(ctx, db.ChatCountThreadsParams{OrganizationID: org.ID, UserID: users["submember"].ID})
	if err != nil || tcCount != 0 {
		t.Fatalf("ChatCountThreads = (%d, %v), want 0", tcCount, err)
	}
	tcList, err := q.ChatListThreads(ctx, db.ChatListThreadsParams{OrganizationID: org.ID, UserID: users["submember"].ID, Limit: 20, Offset: 0})
	if err != nil || len(tcList) != 0 {
		t.Fatalf("ChatListThreads = (%d, %v), want 0", len(tcList), err)
	}
	if _, err := q.ChatGetThread(ctx, db.ChatGetThreadParams{OrganizationID: org.ID, Uuid: deptCh.UUID, UserID: users["submember"].ID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("ChatGetThread on channel = %v, want ErrNoRows", err)
	}

	// 5. Live Authorizer checks work:{org}:channel:{uuid} with the same rule.
	authzLive := live.Authorizer{
		Resolver: testResolver{
			users["submember"].ID:    {ID: org.ID, UUID: org.UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
			users["parentmember"].ID: {ID: org.ID, UUID: org.UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
			users["outsider"].ID:     {ID: org.ID, UUID: org.UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
		},
		Queries:  q,
		Work:     usecase.New(testEntitlement{orgID: org.ID}),
		Checker:  az,
		Projects: live.DBProjectResolver{Queries: q},
		Channels: live.DBChannelResolver{Queries: q},
	}

	for _, tc := range []struct {
		name    string
		user    uuid.UUID
		channel uuid.UUID
		want    bool
	}{
		{"submember subscribes subCh", users["submember"].Uuid, subCh.UUID, true},
		{"submember subscribes deptCh", users["submember"].Uuid, deptCh.UUID, true},
		{"submember subscribes projCh", users["submember"].Uuid, projCh.UUID, true},
		{"submember denied parentCh", users["submember"].Uuid, parentCh.UUID, false},
		{"parentmember denied subCh", users["parentmember"].Uuid, subCh.UUID, false},
		{"outsider denied deptCh", users["outsider"].Uuid, deptCh.UUID, false},
	} {
		ok, err := authzLive.CanSubscribeChannel(ctx, tc.user, false, realtime.WorkChatChannel(org.UUID, tc.channel))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if ok != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, ok, tc.want)
		}
	}

	// A reply stays out of the main stream and is counted on its message (TMS-40).
	author, reader := users["submember"].ID, users["parentmember"].ID
	msg, err = chUC.PostMessage(ctx, org.ID, author, deptCh.UUID, model.PostChannelMessageInput{Body: "question", ClientID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := chUC.PostMessage(ctx, org.ID, reader, deptCh.UUID, model.PostChannelMessageInput{Body: "reply", ClientID: uuid.New(), ParentUUID: &msg.UUID})
	if err != nil {
		t.Fatalf("reply: %v", err)
	}
	main, total, err := chUC.ListMessages(ctx, org.ID, author, deptCh.UUID, 20, 0)
	if err != nil || total != 1 || len(main) != 1 || main[0].UUID != msg.UUID || main[0].ReplyCount != 1 {
		t.Fatalf("main stream = %+v (%d) %v", main, total, err)
	}
	replies, total, err := chUC.ListReplies(ctx, org.ID, author, deptCh.UUID, msg.UUID, 20, 0)
	if err != nil || total != 1 || len(replies) != 1 || replies[0].UUID != reply.UUID {
		t.Fatalf("replies = %+v (%d) %v", replies, total, err)
	}
	if _, err := chUC.PostMessage(ctx, org.ID, author, deptCh.UUID, model.PostChannelMessageInput{Body: "deeper", ClientID: uuid.New(), ParentUUID: &reply.UUID}); !errors.Is(err, model.ErrMessageNotFound) {
		t.Fatalf("reply to a reply = %v, want ErrMessageNotFound", err)
	}
	if _, err := chUC.PostMessage(ctx, org.ID, author, subCh.UUID, model.PostChannelMessageInput{Body: "elsewhere", ClientID: uuid.New(), ParentUUID: &msg.UUID}); !errors.Is(err, model.ErrMessageNotFound) {
		t.Fatalf("reply across channels = %v, want ErrMessageNotFound", err)
	}
	if _, _, err := chUC.ListReplies(ctx, org.ID, users["outsider"].ID, deptCh.UUID, msg.UUID, 20, 0); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("outsider ListReplies = %v, want ErrChannelNotFound", err)
	}
	root, err := chUC.PostMessage(ctx, org.ID, author, subCh.UUID, model.PostChannelMessageInput{Body: "root", ClientID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := chUC.PostMessage(ctx, org.ID, author, subCh.UUID, model.PostChannelMessageInput{Body: "child", ClientID: uuid.New(), ParentUUID: &root.UUID}); err != nil {
		t.Fatal(err)
	}
	if err := chUC.DeleteMessage(ctx, org.ID, author, subCh.UUID, root.UUID); err != nil {
		t.Fatal(err)
	}
	main, _, err = chUC.ListMessages(ctx, org.ID, author, subCh.UUID, 20, 0)
	if err != nil || len(main) != 1 || !main[0].Deleted || main[0].Body != "" || main[0].ReplyCount != 1 {
		t.Fatalf("deleted message with replies = %+v %v", main, err)
	}
	// Files (TMS-41): only the sender adds, readers of the channel download,
	// deleting the message takes them away.
	files := attachmentsusecase.New(attachmentsrepository.NewPostgres(pool, q), storage.NewMemory(), "work-test-secret", config.AttachmentConfig{}, nil)
	chUC.WithFiles(files)
	scope := orgctx.Scope{ID: org.ID, UUID: org.UUID}
	doc, err := chUC.PostMessage(ctx, org.ID, author, deptCh.UUID, model.PostChannelMessageInput{Body: "rapor", ClientID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := chUC.MayAttach(ctx, org.ID, users["admin"].ID, deptCh.UUID, doc.UUID); err == nil {
		t.Fatal("only the sender may add a file")
	}
	added, err := chUC.Attach(ctx, scope, author, deptCh.UUID, doc.UUID, "rapor.txt", "text/plain", strings.NewReader("içerik"))
	if err != nil {
		t.Fatal(err)
	}
	listed, _, err := chUC.ListMessages(ctx, org.ID, author, deptCh.UUID, 20, 0)
	if err != nil || len(listed[0].Files) != 1 || listed[0].Files[0].UUID != added.UUID {
		t.Fatalf("files on the message = %+v %v", listed[0], err)
	}
	if _, err := chUC.FileURL(ctx, org.ID, author, deptCh.UUID, doc.UUID, added.UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := chUC.FileURL(ctx, org.ID, users["outsider"].ID, deptCh.UUID, doc.UUID, added.UUID); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("outsider FileURL = %v, want ErrChannelNotFound", err)
	}
	if err := chUC.DeleteMessage(ctx, org.ID, author, deptCh.UUID, doc.UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := chUC.FileURL(ctx, org.ID, author, deptCh.UUID, doc.UUID, added.UUID); !errors.Is(err, model.ErrMessageNotFound) {
		t.Fatalf("file of a deleted message = %v", err)
	}

	// 4. The announcement channel of a department stands beside its chat channel
	//    and only a manager writes in it (TMS-42).
	in := model.OpenChannelInput{Scope: "department", UUID: dept.Uuid, Announcement: true}
	if _, _, err := chUC.Open(ctx, org.ID, users["submember"].ID, in); !errors.Is(err, model.ErrAnnouncementReadOnly) {
		t.Fatalf("member opening announcement channel = %v, want ErrAnnouncementReadOnly", err)
	}
	if _, _, err := chUC.Open(ctx, org.ID, outsiderID, in); !errors.Is(err, model.ErrChannelNotFound) {
		t.Fatalf("outsider opening announcement channel = %v, want ErrChannelNotFound", err)
	}
	annCh, created, err := chUC.Open(ctx, org.ID, users["admin"].ID, in)
	if err != nil || !created || annCh.UUID == deptCh.UUID || !annCh.CanPost {
		t.Fatalf("manager Open announcement = (%+v, %v, %v)", annCh, created, err)
	}
	ann, err := chUC.PostMessage(ctx, org.ID, users["admin"].ID, annCh.UUID, model.PostChannelMessageInput{Body: "Yarın bakım var", ClientID: uuid.New()})
	if err != nil {
		t.Fatalf("manager PostMessage: %v", err)
	}
	for _, c := range []model.PostChannelMessageInput{
		{Body: "ben de yazayım", ClientID: uuid.New()},
		{Body: "yanıt", ClientID: uuid.New(), ParentUUID: &ann.UUID},
	} {
		if _, err := chUC.PostMessage(ctx, org.ID, users["submember"].ID, annCh.UUID, c); !errors.Is(err, model.ErrAnnouncementReadOnly) {
			t.Fatalf("member writing an announcement = %v, want ErrAnnouncementReadOnly", err)
		}
	}
	read, _, err := chUC.ListMessages(ctx, org.ID, users["submember"].ID, annCh.UUID, 20, 0)
	if err != nil || len(read) != 1 {
		t.Fatalf("member reading announcements = (%d, %v), want 1", len(read), err)
	}
	memberList, _, err := chUC.List(ctx, org.ID, users["submember"].ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	var annListed bool
	for _, c := range memberList {
		if c.UUID == annCh.UUID {
			annListed = c.Announcement && !c.CanPost && c.Unread == 1
		}
	}
	if !annListed {
		t.Fatalf("member list = %+v, want the announcement channel, read only, 1 unread", memberList)
	}
	facts := usecase.TaskFacts{Queries: q, Checker: az}
	info, ok, err := facts.Announcement(ctx, org.ID, annCh.UUID, ann.UUID)
	if err != nil || !ok || info.AuthorID != users["admin"].ID || info.Body != "Yarın bakım var" {
		t.Fatalf("Announcement = (%+v, %v, %v)", info, ok, err)
	}
	if !slices.Contains(info.AudienceIDs, users["submember"].ID) || !slices.Contains(info.AudienceIDs, users["parentmember"].ID) || slices.Contains(info.AudienceIDs, outsiderID) {
		t.Fatalf("audience = %v", info.AudienceIDs)
	}
	if _, ok, err := facts.Announcement(ctx, org.ID, deptCh.UUID, msg.UUID); err != nil || ok {
		t.Fatalf("chat message as announcement = (%v, %v), want none", ok, err)
	}

	// 5. A task opened from a message stays linked to it (TMS-43).
	note, err := chUC.PostMessage(ctx, org.ID, users["submember"].ID, projCh.UUID, model.PostChannelMessageInput{Body: "Giriş ekranı bozuk", ClientID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	taskUC := usecase.NewTasks(projUC)
	title := "Giriş ekranı bozuk"
	opened, err := taskUC.Create(adminCtx, org.ID, users["admin"].ID, proj.UUID, model.TaskInput{Title: &title, SourceMessageUUID: &note.UUID})
	if err != nil {
		t.Fatalf("Create from message: %v", err)
	}
	// The owner manages the department, not the project channel's members only.
	seen, err := taskUC.Get(ctx, org.ID, users["submember"].ID, opened.UUID)
	if err != nil || seen.Source == nil || seen.Source.MessageUUID != note.UUID || seen.Source.ThreadUUID != projCh.UUID || seen.Source.Kind != "channel" {
		t.Fatalf("task source = (%+v, %v)", seen.Source, err)
	}
	linked, err := taskUC.MessageTasks(ctx, org.ID, users["submember"].ID, []string{note.UUID.String()})
	if err != nil || len(linked) != 1 || linked[0].UUID != opened.UUID || linked[0].MessageUUID != note.UUID {
		t.Fatalf("message tasks = (%+v, %v)", linked, err)
	}
	if none, err := taskUC.MessageTasks(ctx, org.ID, outsiderID, []string{note.UUID.String()}); err != nil || len(none) != 0 {
		t.Fatalf("outsider message tasks = (%+v, %v), want none", none, err)
	}
	unknown := uuid.New()
	var invalidSource *usecase.ValidationError
	if _, err := taskUC.Create(adminCtx, org.ID, users["admin"].ID, proj.UUID, model.TaskInput{Title: &title, SourceMessageUUID: &unknown}); !errors.As(err, &invalidSource) {
		t.Fatalf("unknown source message = %v, want a validation error", err)
	}
}
