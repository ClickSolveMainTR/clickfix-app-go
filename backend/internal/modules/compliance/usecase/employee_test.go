package usecase_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/compliance/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type employee struct {
	fixture
	ali, veli db.User
	task      int64
	key       string
}

// employeeSetup gives ali and veli a membership and the same kinds of data.
// Everything ali may not get back carries the word GİZLİ.
func employeeSetup(t *testing.T) employee {
	t.Helper()
	f := employee{fixture: setup(t)}
	ctx := context.Background()
	f.svc.DeletionGrace = 48 * time.Hour
	user := func(name string) db.User {
		u, err := f.svc.Repo.Q.CreateUser(ctx, db.CreateUserParams{Email: strings.ToLower(name) + "-" + uuid.NewString()[:8] + "@example.test", PasswordHash: "HASH-SECRET", Name: name, Surname: "Çalışan", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = f.pool.Exec(ctx, "DELETE FROM internal_messages WHERE sender_id = $1", u.ID)
			_, _ = f.pool.Exec(ctx, "DELETE FROM internal_threads WHERE created_by = $1", u.ID)
			_, _ = f.pool.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID)
		})
		return u
	}
	f.ali, f.veli = user("Ali"), user("Veli")
	f.join(t, f.org, f.ali.ID)
	f.join(t, f.org, f.veli.ID)
	f.exec(t, "UPDATE organization_members SET sip_credentials_encrypted = 'SIP-SECRET' WHERE organization_id = $1", f.org)
	dep := f.id(t, "INSERT INTO departments (organization_id, name) VALUES ($1, 'Birim') RETURNING id", f.org)
	project := f.id(t, "INSERT INTO work_projects (organization_id, owner_department_id, key, name) VALUES ($1, $2, 'EMP', 'Proje') RETURNING id", f.org, dep)
	add := func(u db.User, text string) int64 {
		f.exec(t, "INSERT INTO work_project_members (organization_id, project_id, user_id, role) VALUES ($1, $2, $3, 'editor')", f.org, project, u.ID)
		task := f.id(t, `INSERT INTO work_tasks (organization_id, project_id, number, title, description, status_id, priority_id, status_kind, priority_kind, assignee_user_id, created_by)
			SELECT $1, $2, $3, $4::text, $4::text, s.id, p.id, s.kind, p.kind, $5, $5 FROM work_config_items s, work_config_items p
			WHERE s.organization_id = $1 AND s.kind = 'status' AND p.organization_id = $1 AND p.kind = 'priority' LIMIT 1 RETURNING id`, f.org, project, u.ID, "görev "+text, u.ID)
		comment := f.id(t, "INSERT INTO work_comments (organization_id, task_id, author_user_id, body) VALUES ($1, $2, $3, $4) RETURNING id", f.org, task, u.ID, "yorum "+text)
		f.exec(t, "INSERT INTO work_comment_edits (organization_id, comment_id, previous_body) VALUES ($1, $2, $3)", f.org, comment, "eski yorum "+text)
		f.exec(t, "INSERT INTO work_comment_mentions (organization_id, comment_id, user_id) VALUES ($1, $2, $3)", f.org, comment, u.ID)
		f.exec(t, "INSERT INTO work_task_mentions (organization_id, task_id, user_id) VALUES ($1, $2, $3)", f.org, task, u.ID)
		f.exec(t, "INSERT INTO work_time_entries (organization_id, project_id, task_id, user_id, started_at, ended_at, note, manual) VALUES ($1, $2, $3, $4, now() - interval '2 hours', now(), $5, true)", f.org, project, task, u.ID, "zaman "+text)
		f.exec(t, "INSERT INTO work_task_views (organization_id, project_id, owner_user_id, name, filters) VALUES ($1, $2, $3, $4, '{}')", f.org, project, u.ID, "görünüm "+text)
		page := f.id(t, "INSERT INTO work_pages (organization_id, project_id, title, created_by) VALUES ($1, $2, 'Sayfa', $3) RETURNING id", f.org, project, u.ID)
		f.exec(t, "INSERT INTO work_page_versions (organization_id, page_id, version, title, body, saved_by) VALUES ($1, $2, 1, 'Sayfa', $3, $4)", f.org, page, "sayfa "+text, u.ID)
		f.exec(t, "INSERT INTO work_break_glass (organization_id, user_id, reason, starts_at, expires_at) VALUES ($1, $2, $3, now() - interval '3 hours', now() - interval '1 hour')", f.org, u.ID, "gerekçe "+text)
		thread := f.id(t, "INSERT INTO internal_threads (organization_id, kind, title, created_by) VALUES ($1, 'group', $2, $3) RETURNING id", f.org, "başlık GİZLİ", u.ID)
		f.exec(t, "INSERT INTO internal_messages (organization_id, thread_id, sender_id, body, client_id) VALUES ($1, $2, $3, $4, gen_random_uuid())", f.org, thread, u.ID, "sohbet "+text)
		f.exec(t, "INSERT INTO messages (organization_id, conversation_id, direction, sender_type, sender_user_id, status, content, content_attributes) VALUES ($1, $2, 'out', 'agent', $3, 'sent', $4, '{\"to\":\"GİZLİ@example.test\"}')", f.org, f.conv, u.ID, "müşteri mesajı "+text)
		f.exec(t, "INSERT INTO activity_events (organization_id, actor_user_id, action, resource, payload, ip_address, user_agent) VALUES ($1, $2, 'test.done', 'test', '{\"name\":\"GİZLİ\"}', '10.0.0.7', $3)", f.org, u.ID, "tarayıcı "+text)
		f.exec(t, "INSERT INTO notifications (organization_id, user_id, channel, body) VALUES ($1, $2, 'inapp', 'x')", f.org, u.ID)
		return task
	}
	f.task = add(f.ali, "ALININ")
	add(f.veli, "GİZLİ")
	channel := f.id(t, "INSERT INTO internal_threads (organization_id, kind, title, created_by) VALUES ($1, 'channel', 'Kanal', $2) RETURNING id", f.org, f.veli.ID)
	f.exec(t, "INSERT INTO work_channels (organization_id, thread_id, department_id) SELECT $1, $2, min(id) FROM departments WHERE organization_id = $1", f.org, channel)
	for _, r := range []struct {
		by, decider  int64
		reason, says string
	}{{f.ali.ID, f.veli.ID, "gerekçe ALININ", "karar GİZLİ"}, {f.veli.ID, f.ali.ID, "gerekçe GİZLİ", "karar ALININ"}} {
		f.exec(t, `INSERT INTO work_chat_reviews (organization_id, thread_id, requested_by, reason, range_from, range_to, duration_hours, status, decided_at, decided_by, decision_reason)
			VALUES ($1, $2, $3, $4, now() - interval '2 days', now() - interval '1 day', 1, 'rejected', now(), $5, $6)`, f.org, channel, r.by, r.reason, r.decider, r.says)
	}
	f.exec(t, `WITH n AS (INSERT INTO work_privacy_notices (organization_id, audience, version, title, body) VALUES ($1, 'employee', 1, 'Aydınlatma', 'Metin') RETURNING id)
		INSERT INTO work_privacy_reads (organization_id, notice_id, user_id) SELECT $1, id, $2 FROM n`, f.org, f.ali.ID)
	f.key = "orgs/test/" + uuid.NewString()
	for _, status := range []string{"clean", "infected"} {
		key := f.key
		if status != "clean" {
			key += "-bad"
		}
		if err := f.store.Upload(ctx, storage.File{Body: strings.NewReader("dosya " + status)}, key); err != nil {
			t.Fatal(err)
		}
		f.exec(t, "INSERT INTO attachments (organization_id, uploaded_by, filename, content_type, size_bytes, sha256, object_key, scan_status) VALUES ($1, $2, $3, 'text/plain', 5, 'hash', $4, $5)", f.org, f.ali.ID, status+".txt", key, status)
	}
	// The same person at another organization.
	f.exec(t, "INSERT INTO activity_events (organization_id, actor_user_id, action, resource, user_agent) VALUES ($1, $2, 'GİZLİ.other', 'test', 'öteki')", f.other, f.ali.ID)
	return f
}

func (f employee) join(t *testing.T, org, user int64) {
	t.Helper()
	f.exec(t, "INSERT INTO organization_members (organization_id, user_id, role_id) SELECT $1, $2, id FROM roles WHERE slug = 'admin' AND scope = 'tenant' AND organization_id IS NULL", org, user)
}

func (f employee) leave(t *testing.T, user int64) {
	t.Helper()
	f.exec(t, "DELETE FROM organization_members WHERE organization_id = $1 AND user_id = $2", f.org, user)
}

func (f employee) ask(t *testing.T, u db.User, kind string) usecase.EmployeeRequest {
	t.Helper()
	r, err := f.svc.CreateEmployeeRequest(context.Background(), f.org, f.veli.ID, usecase.EmployeeRequestInput{UserUUID: u.Uuid, Kind: kind, ReceivedOn: "2026-12-01"})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f employee) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f employee) status(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var s string
	if err := f.pool.QueryRow(context.Background(), "SELECT status FROM data_subject_requests WHERE organization_id = $1 AND uuid = $2", f.org, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEmployeeExport(t *testing.T) {
	f := employeeSetup(t)
	ctx := context.Background()
	// More than one page of one list.
	f.exec(t, "INSERT INTO work_comments (organization_id, task_id, author_user_id, body) SELECT $1, $2, $3, 'uzun ' || g FROM generate_series(1, 1100) g", f.org, f.task, f.ali.ID)

	req := f.ask(t, f.ali, "export")
	if req.DueOn != "2026-12-31" || req.Status != "pending" || req.Downloadable || req.Subject.UUID != f.ali.Uuid {
		t.Errorf("request = %+v", req)
	}
	if err := f.svc.Process(ctx, f.other, req.UUID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("processed for another organization: %v", err)
	}
	if err := f.svc.Process(ctx, f.org, req.UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.OpenEmployeeExport(ctx, f.other, f.veli.ID, req.UUID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("opened by another organization: %v", err)
	}
	body, err := f.svc.OpenEmployeeExport(ctx, f.org, f.veli.ID, req.UUID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(body)
	_ = body.Close()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	files, all := map[string]string{}, ""
	for _, e := range z.File {
		r, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		_ = r.Close()
		files[e.Name] = string(b)
		all += string(b)
	}
	for name, want := range map[string]string{
		"account.json": f.ali.Email, "membership.json": "member_since", "teams.json": "[", "work_roles.json": "[", "projects.json": "EMP", "sprints.json": "[", "milestones.json": "[", "goals.json": "[", "wiki_pages.json": "sayfa ALININ", "automations.json": "[",
		"tasks.json": "görev ALININ", "comments.json": "eski yorum ALININ", "mentions.json": "comment_uuid", "task_mentions.json": "task_uuid", "time_entries.json": "zaman ALININ",
		"task_views.json": "görünüm ALININ", "chat_messages.json": "sohbet ALININ", "customer_messages.json": "müşteri mesajı ALININ",
		"access_requests.json": "[", "access_reviews.json": "[", "break_glass.json": "gerekçe ALININ", "chat_reviews.json": "karar ALININ", "privacy_reads.json": "Aydınlatma", "work_audit.json": "[",
		"activity.json": "10.0.0.7", "attachments.json": "clean.txt",
	} {
		if !strings.Contains(files[name], want) {
			t.Errorf("%s has no %q: %.300s", name, want, files[name])
		}
	}
	for _, secret := range []string{"GİZLİ", "SECRET", f.veli.Email, "private@example.test", "Özel kişi", "Private transcript", "dosya infected", "infected.txt"} {
		if strings.Contains(all, secret) {
			t.Errorf("the archive has %q", secret)
		}
	}
	if !strings.Contains(all, "dosya clean") {
		t.Error("the uploaded file is missing")
	}
	if n := strings.Count(files["comments.json"], `"task_uuid"`); n != 1101 {
		t.Errorf("%d comments, want 1101", n)
	}

	// The endpoints of customers do not know the request.
	if _, err := f.svc.Repo.Q.ComplianceGetRequest(ctx, db.ComplianceGetRequestParams{OrganizationID: f.org, Uuid: req.UUID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("customer endpoint: %v", err)
	}
	if items, total, err := f.svc.ListRequests(ctx, f.org, 20, 0); err != nil || total != 0 || len(items) != 0 {
		t.Errorf("customer log: %d of %d, %v", len(items), total, err)
	}
	items, total, err := f.svc.EmployeeRequests(ctx, f.org, 20, 0)
	if err != nil || total != 1 || len(items) != 1 || !items[0].Downloadable || items[0].Subject.Name != "Ali Çalışan" {
		t.Errorf("log: %+v %d %v", items, total, err)
	}
	if _, total, _ = f.svc.EmployeeRequests(ctx, f.other, 20, 0); total != 0 {
		t.Error("another organization sees the log")
	}
}

func TestEmployeeSubjects(t *testing.T) {
	f := employeeSetup(t)
	ctx := context.Background()
	find := func(org int64, q string) []string {
		t.Helper()
		got, err := f.svc.EmployeeSubjects(ctx, org, q)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, s := range got {
			out = append(out, fmt.Sprint(s.Name, " ", s.Member, " ", s.AccountWillClose))
		}
		return out
	}
	same := func(what string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", what, got, want)
		}
	}
	same("members", find(f.org, ""), "Ali Çalışan true true", "Veli Çalışan true true")
	f.leave(t, f.ali.ID)
	same("after leaving", find(f.org, ""), "Veli Çalışan true true")
	same("former by name", find(f.org, "ali ç"), "Ali Çalışan false true")
	same("former by address", find(f.org, f.ali.Email), "Ali Çalışan false true")
	same("no trace here", find(f.other, f.veli.Email))
	f.join(t, f.other, f.ali.ID)
	same("elsewhere a member", find(f.org, f.ali.Email), "Ali Çalışan false false")

	for name, in := range map[string]usecase.EmployeeRequestInput{
		"kind":   {UserUUID: f.ali.Uuid, Kind: "x", ReceivedOn: "2026-12-01"},
		"day":    {UserUUID: f.ali.Uuid, Kind: "export", ReceivedOn: "1.12.2026"},
		"future": {UserUUID: f.ali.Uuid, Kind: "export", ReceivedOn: time.Now().AddDate(0, 0, 3).Format(time.DateOnly)},
	} {
		if _, err := f.svc.CreateEmployeeRequest(ctx, f.org, f.veli.ID, in); !errors.Is(err, usecase.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.svc.CreateEmployeeRequest(ctx, f.other, f.veli.ID, usecase.EmployeeRequestInput{UserUUID: f.veli.Uuid, Kind: "export", ReceivedOn: "2026-12-01"}); !errors.Is(err, usecase.ErrSubjectNotFound) {
		t.Errorf("person of another organization: %v", err)
	}
	if _, err := f.svc.CreateEmployeeRequest(ctx, f.org, f.veli.ID, usecase.EmployeeRequestInput{UserUUID: f.veli.Uuid, Kind: "erase", ReceivedOn: "2026-12-01"}); !errors.Is(err, usecase.ErrSubjectIsMember) {
		t.Errorf("erasing a member: %v", err)
	}
}

func TestEmployeeErasure(t *testing.T) {
	f := employeeSetup(t)
	ctx := context.Background()
	q := f.svc.Repo.Q
	export := f.ask(t, f.ali, "export")
	if err := f.svc.Process(ctx, f.org, export.UUID); err != nil {
		t.Fatal(err)
	}
	var archive string
	if err := f.pool.QueryRow(ctx, "SELECT object_key FROM data_subject_requests WHERE organization_id = $1 AND uuid = $2", f.org, export.UUID).Scan(&archive); err != nil || archive == "" {
		t.Fatal(archive, err)
	}
	f.leave(t, f.ali.ID)

	// Somebody who came back is not erased, now or when they leave again.
	back := f.ask(t, f.ali, "erase")
	f.join(t, f.org, f.ali.ID)
	if err := f.svc.Process(ctx, f.org, back.UUID); err != nil || f.status(t, back.UUID) != "cancelled" {
		t.Fatalf("member again: %s %v", f.status(t, back.UUID), err)
	}
	f.leave(t, f.ali.ID)
	if err := f.svc.Process(ctx, f.org, back.UUID); err != nil {
		t.Fatal(err)
	}
	notes := func(u db.User) int {
		return f.count(t, "SELECT count(*) FROM work_time_entries WHERE organization_id = $1 AND user_id = $2 AND note <> ''", f.org, u.ID)
	}
	if notes(f.ali) != 1 {
		t.Fatal("the cancelled request erased something")
	}

	req := f.ask(t, f.ali, "erase")
	f.store.fail = true
	if err := f.svc.Process(ctx, f.org, req.UUID); err == nil {
		t.Fatal("a storage failure must fail the erasure")
	}
	if u, _ := q.GetUserByID(ctx, f.ali.ID); notes(f.ali) != 1 || u.Status != "active" || f.status(t, req.UUID) != "pending" {
		t.Fatal("a failed erasure changed something")
	}
	f.store.fail = false
	for range 2 {
		if err := f.svc.Process(ctx, f.org, req.UUID); err != nil {
			t.Fatal(err)
		}
	}
	if f.status(t, req.UUID) != "completed" {
		t.Error(f.status(t, req.UUID))
	}
	if ok, _ := f.store.Exists(ctx, archive); ok {
		t.Error("the old export is still there")
	}
	left := func(u db.User) []int {
		n := []int{}
		for _, sql := range []string{
			"work_time_entries WHERE note <> '' AND user_id", "work_task_views WHERE owner_user_id", "work_comment_mentions WHERE user_id", "work_task_mentions WHERE user_id",
			"notifications WHERE user_id", "work_break_glass WHERE reason LIKE 'gerek%' AND user_id", "activity_events WHERE (ip_address IS NOT NULL OR user_agent IS NOT NULL OR payload <> '{}') AND actor_user_id",
		} {
			n = append(n, f.count(t, "SELECT count(*) FROM "+sql+" = $2 AND organization_id = $1", f.org, u.ID))
		}
		return n
	}
	if got := left(f.ali); !slices.Equal(got, []int{0, 0, 0, 0, 0, 0, 0}) {
		t.Errorf("left of ali: %v", got)
	}
	if got := left(f.veli); !slices.Equal(got, []int{1, 1, 1, 1, 1, 1, 1}) {
		t.Errorf("left of veli: %v", got)
	}
	// Each reason goes with the person who wrote it.
	if n := f.count(t, `SELECT count(*) FROM work_chat_reviews WHERE organization_id = $1 AND
		((requested_by = $2 AND reason = 'Silindi (KVKK)' AND decision_reason = 'karar GİZLİ') OR (decided_by = $2 AND reason = 'gerekçe GİZLİ' AND decision_reason = 'Silindi (KVKK)'))`, f.org, f.ali.ID); n != 2 {
		t.Errorf("%d chat reviews as expected, want 2", n)
	}
	// The work stays, and so do the hours, the record of reading and the other organization.
	for what, sql := range map[string]string{
		"comment": "work_comments WHERE organization_id = $1 AND author_user_id = $2", "hours": "work_time_entries WHERE organization_id = $1 AND user_id = $2",
		"chat": "internal_messages WHERE organization_id = $1 AND sender_id = $2 AND body <> ''", "message": "messages WHERE organization_id = $1 AND sender_user_id = $2 AND content <> ''",
		"read": "work_privacy_reads WHERE organization_id = $1 AND user_id = $2",
	} {
		if n := f.count(t, "SELECT count(*) FROM "+sql, f.org, f.ali.ID); n != 1 {
			t.Errorf("%s: %d", what, n)
		}
	}
	if n := f.count(t, "SELECT count(*) FROM activity_events WHERE organization_id = $1 AND actor_user_id = $2 AND user_agent = 'öteki'", f.other, f.ali.ID); n != 1 {
		t.Error("another organization lost data")
	}
	if ok, _ := f.store.Exists(ctx, f.key); !ok {
		t.Error("the file of the organization is gone")
	}
	// Nothing else needs the account.
	u, err := q.GetUserByID(ctx, f.ali.ID)
	if err != nil || u.Status != "disabled" || time.Until(u.DeletionDueAt.Time) < 47*time.Hour {
		t.Errorf("account: %s due %v, %v", u.Status, u.DeletionDueAt.Time, err)
	}
	if n := f.count(t, "SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.subject_request.%'", f.org); n != 6 {
		t.Errorf("%d events, want 6", n)
	}
	if n := f.count(t, "SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND resource = 'work.subject_requests'", f.org); n != 6 {
		t.Errorf("%d audit records, want 6", n)
	}
}

func TestEmployeeErasureKeepsAccountInUse(t *testing.T) {
	for _, use := range []string{"organization", "platform"} {
		t.Run(use, func(t *testing.T) {
			f := employeeSetup(t)
			ctx := context.Background()
			if use == "organization" {
				f.join(t, f.other, f.ali.ID)
			} else {
				f.exec(t, "INSERT INTO user_roles (user_id, role_id) SELECT $1, ur.role_id FROM role_permissions ur JOIN roles r ON r.id = ur.role_id AND r.scope = 'platform' LIMIT 1", f.ali.ID)
			}
			f.leave(t, f.ali.ID)
			if err := f.svc.Process(ctx, f.org, f.ask(t, f.ali, "erase").UUID); err != nil {
				t.Fatal(err)
			}
			if u, err := f.svc.Repo.Q.GetUserByID(ctx, f.ali.ID); err != nil || u.Status != "active" || u.DeletionDueAt.Valid {
				t.Errorf("account: %s %v %v", u.Status, u.DeletionDueAt, err)
			}
			if use == "organization" && f.count(t, "SELECT count(*) FROM organization_members WHERE organization_id = $1 AND user_id = $2", f.other, f.ali.ID) != 1 {
				t.Error("the other membership is gone")
			}
		})
	}
}
