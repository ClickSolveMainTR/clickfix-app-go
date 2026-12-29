package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments"
	attachmentshandler "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/handler"
	attachmentsmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/model"
	attachmentsrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/repository"
	attachmentsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/usecase"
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
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// wordScanner finds a virus in files that say so. hook runs during the scan.
type wordScanner struct{ hook func() }

func (s *wordScanner) Scan(_ context.Context, in attachmentsusecase.ScanInput) (attachmentsusecase.ScanResult, error) {
	if s.hook != nil {
		s.hook()
	}
	switch {
	case bytes.Contains(in.Data, []byte("virus")):
		return attachmentsusecase.ScanResult{Status: attachmentsmodel.ScanInfected, Detail: "Test-Signature"}, nil
	case bytes.Contains(in.Data, []byte("down")):
		return attachmentsusecase.ScanResult{}, errors.New("scanner down")
	}
	return attachmentsusecase.ScanResult{Status: attachmentsmodel.ScanClean}, nil
}

// TestTaskAttachments covers TMS-25 over HTTP: adding, reading and deleting
// files, the quarantine, who may do what, isolation, events and audit.
func TestTaskAttachments(t *testing.T) {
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
	// lead manages the project, eda and can edit it, ali views it; outsider
	// may read the attachments of the organization but not see the project.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "eda", "can", "ali", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "file-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "File " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "eda", "can", "ali", "outsider"} {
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
	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: d.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}
	if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil); err != nil {
		t.Fatal(err)
	}
	store, scanner := storage.NewMemory(), &wordScanner{}
	files := attachmentsusecase.New(attachmentsrepository.NewPostgres(pool, q), store, "work-test-secret", config.AttachmentConfig{MaxFileBytes: 1 << 10}, nil).WithScanner(scanner)
	projects := usecase.NewProjects(pool, q, az, az)
	tasks := usecase.NewTasks(projects).WithFiles(files)
	key, restricted := "MOB", "restricted"
	mob, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &restricted, OwnerDepartmentUUID: &d.Uuid})
	if err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]string{"eda": authz.Editor, "can": authz.Editor, "ali": authz.Viewer} {
		if _, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, mob.UUID, users[name].Uuid, model.MemberInput{Role: role}); err != nil {
			t.Fatal(err)
		}
	}
	newTask := func(title string, parent *uuid.UUID) model.TaskDetail {
		t.Helper()
		in := model.TaskInput{Title: &title}
		if parent != nil {
			in.ParentUUID = model.Optional[uuid.UUID]{Set: true, Value: parent}
		}
		task, err := tasks.Create(ctx, orgs["a"], users["lead"].ID, mob.UUID, in)
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	task, other := newTask("Giriş", nil), newTask("Çıkış", nil)

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: true, orgs["b"]: true}})
	work.RegisterTaskRoutes(mux, svc, handler.NewTasks(tasks, activity.NewRecorder(q, nil)), tokens, ids, configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs})
	attachments.RegisterRoutes(mux, attachmentshandler.New(files, nil), tokens, ids, orgSvc)

	const get, post, del = http.MethodGet, http.MethodPost, http.MethodDelete
	send := func(as, org, method, path, contentType string, body []byte, want int, dst any) string {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set("Content-Type", contentType)
		if strings.HasPrefix(path, "/v1/tenant") {
			org = orgUUIDs[org].String()
		}
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s %s in %s = %d, want %d: %s", as, method, path, org, rr.Code, want, rr.Body)
		}
		if dst != nil {
			if err := json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}); err != nil {
				t.Fatal(err)
			}
		}
		return rr.Body.String()
	}
	call := func(as, org, method, path string, want int, dst any) string {
		t.Helper()
		return send(as, org, method, path, "application/json", nil, want, dst)
	}
	form := func(name, content string, fields map[string]string) (string, []byte) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, v := range fields {
			_ = w.WriteField(k, v)
		}
		part, _ := w.CreateFormFile("file", name)
		_, _ = part.Write([]byte(content))
		_ = w.Close()
		return w.FormDataContentType(), buf.Bytes()
	}
	upload := func(as, org, path, name, content string, want int, dst any) string {
		t.Helper()
		contentType, body := form(name, content, nil)
		return send(as, org, post, path, contentType, body, want, dst)
	}
	of := func(id uuid.UUID) string { return "/v1/work/tasks/" + id.String() + "/attachments" }
	list := of(task.UUID)
	path := func(a model.TaskAttachment) string { return list + "/" + a.UUID.String() }
	var page struct {
		Items []model.TaskAttachment
		Total int64
	}

	// An editor adds a file; whoever sees the task reads it through a link.
	var a model.TaskAttachment
	upload("eda", "a", list, "not.txt", "merhaba", 201, &a)
	if a.Filename != "not.txt" || a.SizeBytes != 7 || a.Quarantined || !a.CanDelete || a.Uploader == nil || a.Uploader.Name != "eda" {
		t.Fatalf("attachment = %+v", a)
	}
	call("ali", "a", get, list, 200, &page)
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].UUID != a.UUID || page.Items[0].CanDelete {
		t.Fatalf("page = %+v", page)
	}
	var link attachmentsmodel.SignedURL
	call("ali", "a", post, path(a)+"/signed-url", 200, &link)
	if left := time.Until(link.ExpiresAt); left <= 0 || left > 10*time.Minute {
		t.Fatalf("the link lives %s", left)
	}
	if body := call("ali", "a", get, link.URL, 200, nil); body != "merhaba" {
		t.Fatalf("downloaded %q", body)
	}

	// What is refused leaves nothing behind.
	upload("ali", "a", list, "a.txt", "x", 403, nil)
	upload("eda", "a", list, "a.exe", "x", 415, nil)
	upload("eda", "a", list, "a.txt", strings.Repeat("x", 1<<10+1), 413, nil)
	if body := upload("eda", "a", list, "a.txt", "down", 503, nil); !strings.Contains(body, "SCAN_UNAVAILABLE") {
		t.Fatalf("scanner down = %s", body)
	}
	if n := len(store.Keys()); n != 1 {
		t.Fatalf("%d objects stored", n)
	}

	// An infected file is refused with a general message and kept where nobody
	// reads it.
	if body := upload("eda", "a", list, "kotu.txt", "virus", 422, nil); !strings.Contains(body, "FILE_REJECTED") || strings.Contains(body, "Test-Signature") {
		t.Fatalf("infected = %s", body)
	}
	call("lead", "a", get, list+"?limit=1", 200, &page)
	if page.Total != 2 || len(page.Items) != 1 || !page.Items[0].Quarantined || !page.Items[0].CanDelete {
		t.Fatalf("page = %+v", page)
	}
	bad := page.Items[0]
	if body := call("lead", "a", post, path(bad)+"/signed-url", 409, nil); !strings.Contains(body, "FILE_QUARANTINED") {
		t.Fatalf("link to a quarantined file = %s", body)
	}
	if _, err := files.Open(ctx, orgs["a"], bad.UUID, ""); !errors.Is(err, attachmentsusecase.ErrNotFound) {
		t.Fatalf("opening a quarantined file = %v", err)
	}
	if _, err := files.SignedURL(ctx, orgs["a"], bad.UUID, "", 0); !errors.Is(err, attachmentsusecase.ErrNotFound) {
		t.Fatalf("signing a quarantined file = %v", err)
	}

	// The attachments of the organization do not show files of tasks: not even
	// to who may see the project.
	for _, as := range []string{"outsider", "lead"} {
		var all struct{ Total int64 }
		call(as, "a", get, "/v1/tenant/attachments", 200, &all)
		if all.Total != 0 {
			t.Fatalf("%s finds %d files", as, all.Total)
		}
		for _, x := range [][2]string{{get, ""}, {get, "/download"}, {post, "/signed-url"}, {del, ""}} {
			call(as, "a", x[0], "/v1/tenant/attachments/"+a.UUID.String()+x[1], 404, nil)
		}
	}
	contentType, body := form("a.txt", "x", map[string]string{"owner_type": "work_task", "owner_id": task.UUID.String()})
	send("outsider", "a", post, "/v1/tenant/attachments", contentType, body, 400, nil)

	// Nobody else gets near them, not through another task either.
	for _, x := range [][2]string{{"outsider", "a"}, {"admin", "b"}} {
		call(x[0], x[1], get, list, 404, nil)
		upload(x[0], x[1], list, "a.txt", "x", 404, nil)
		call(x[0], x[1], post, path(a)+"/signed-url", 404, nil)
		call(x[0], x[1], del, path(a), 404, nil)
	}
	wrong := of(other.UUID) + "/" + a.UUID.String()
	call("lead", "a", post, wrong+"/signed-url", 404, nil)
	call("lead", "a", del, wrong, 404, nil)

	// The uploader and a manager delete; links die with the file.
	call("can", "a", del, path(a), 403, nil)
	call("eda", "a", del, path(a), 200, nil)
	call("eda", "a", del, path(a), 404, nil)
	call("ali", "a", get, link.URL, 404, nil)
	call("lead", "a", del, path(bad), 200, nil)
	if n := len(store.Keys()); n != 0 {
		t.Fatalf("%d objects left", n)
	}

	// Deleting a task takes the files of its subtasks along; others stay.
	child := newTask("Alt", &task.UUID)
	upload("eda", "a", list, "a.txt", "1", 201, nil)
	upload("eda", "a", of(child.UUID), "b.txt", "2", 201, nil)
	upload("eda", "a", of(other.UUID), "c.txt", "3", 201, nil)
	if _, err := tasks.Delete(ctx, orgs["a"], users["lead"].ID, task.UUID); err != nil {
		t.Fatal(err)
	}
	if n := len(store.Keys()); n != 1 {
		t.Fatalf("%d objects left, want the one of the other task", n)
	}

	count := func(sql string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, orgs["a"]).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// 4 added, 1 quarantined, 2 deleted: one event and one entry in each log.
	for sql, want := range map[string]int{
		"SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.attachment.%'":        7,
		"SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.attachment.quarantined'": 1,
		"SELECT count(*) FROM activity_events WHERE organization_id = $1 AND action LIKE 'work.tasks.attachment_%'":    7,
		"SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action LIKE 'work.tasks.attachment_%'":  7,
		"SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND payload::text LIKE '%.txt%'":            0,
		"SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND payload::text LIKE '%.txt%'":                0,
	} {
		if n := count(sql); n != want {
			t.Fatalf("%s = %d, want %d", sql, n, want)
		}
	}

	// A task that is deleted during the scan does not keep the file.
	late := newTask("Geç", nil)
	scanner.hook = func() {
		if _, err := tasks.Delete(ctx, orgs["a"], users["lead"].ID, late.UUID); err != nil {
			t.Error(err)
		}
	}
	upload("eda", "a", of(late.UUID), "a.txt", "x", 404, nil)
	scanner.hook = nil
	if n := len(store.Keys()); n != 1 {
		t.Fatalf("%d objects after the late upload", n)
	}
	if n := count("SELECT count(*) FROM attachments WHERE organization_id = $1 AND deleted_at IS NULL"); n != 1 {
		t.Fatalf("%d live files", n)
	}

	// A department the task is dispatched to reads its files but adds none, and
	// gets no further than that task (TMS-61).
	support, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Destek", AiEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO department_members (organization_id, department_id, user_id) VALUES ($1, $2, $3)", orgs["a"], support.ID, users["outsider"].ID); err != nil {
		t.Fatal(err)
	}
	call("outsider", "a", get, of(other.UUID), 404, nil)
	if _, _, err := tasks.Dispatch(ctx, orgs["a"], users["lead"].ID, other.UUID, support.Uuid); err != nil {
		t.Fatal(err)
	}
	call("outsider", "a", get, of(other.UUID), 200, &page)
	if len(page.Items) != 1 || page.Items[0].CanDelete {
		t.Fatalf("dispatched = %+v", page.Items)
	}
	sent, sibling := of(other.UUID)+"/"+page.Items[0].UUID.String(), newTask("Komşu", nil)
	call("outsider", "a", post, sent+"/signed-url", 200, nil)
	call("outsider", "a", del, sent, 403, nil)
	upload("outsider", "a", of(other.UUID), "a.txt", "x", 403, nil)
	call("outsider", "a", get, of(sibling.UUID), 404, nil)
	if _, _, err := tasks.Withdraw(ctx, orgs["a"], users["lead"].ID, other.UUID, support.Uuid); err != nil {
		t.Fatal(err)
	}
	call("outsider", "a", post, sent+"/signed-url", 404, nil)

	// An archived project is read-only.
	if _, _, err := projects.SetArchived(ctx, orgs["a"], users["lead"].ID, mob.UUID, true); err != nil {
		t.Fatal(err)
	}
	upload("eda", "a", of(other.UUID), "a.txt", "x", 409, nil)
	call("eda", "a", get, of(other.UUID), 200, &page)
	if len(page.Items) != 1 || page.Items[0].CanDelete {
		t.Fatalf("archived = %+v", page.Items)
	}
	kept := of(other.UUID) + "/" + page.Items[0].UUID.String()
	call("eda", "a", del, kept, 409, nil)
	call("ali", "a", post, kept+"/signed-url", 200, nil)
}
