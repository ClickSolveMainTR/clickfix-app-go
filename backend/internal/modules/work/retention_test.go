package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/storage"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// retention is an organization with one row in every table of work management
// that names a person: boss and gone are members, and gone wrote everything.
type retention struct {
	*testing.T
	pool       *pgxpool.Pool
	q          *db.Queries
	store      *flakyStore
	run        *usecase.RetentionRun
	svc        *usecase.Retention
	org        db.Organization
	boss, gone db.User
	project    int64
	task       uuid.UUID
}

// flakyStore keeps files in memory and fails while down is set. The rest of the
// driver is not used and panics.
type flakyStore struct {
	*storage.Memory
	unused
	down bool
	// broken is a file that cannot be deleted.
	broken string
}

type unused struct{ storage.Driver }

func (s *flakyStore) ListVersions(_ context.Context, path string) ([]storage.VersionInfo, error) {
	if s.down || path == s.broken {
		return nil, errors.New("storage is down")
	}
	return nil, nil
}

func newRetention(t *testing.T) *retention {
	t.Helper()
	pool, q := auditPool(t)
	ctx := context.Background()
	f := &retention{T: t, pool: pool, q: q, store: &flakyStore{Memory: storage.NewMemory()}}
	rec := activity.NewRecorder(q, nil)
	f.run, f.svc = usecase.NewRetentionRun(pool, q, f.store, rec), usecase.NewRetention(pool, q)
	suffix := uuid.NewString()[:8]
	f.must(pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Retention') RETURNING id, uuid", "retention-"+suffix).Scan(&f.org.ID, &f.org.Uuid))
	for name, u := range map[string]*db.User{"boss": &f.boss, "gone": &f.gone} {
		var err error
		*u, err = q.CreateUser(ctx, db.CreateUserParams{Email: "retention-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "R", Status: "active"})
		f.must(err)
		f.must(q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: f.org.ID, UserID: u.ID}))
	}
	t.Cleanup(func() {
		bg := context.Background()
		for _, sql := range []string{"DELETE FROM outbox_events WHERE organization_id = $1", "DELETE FROM activity_events WHERE organization_id = $1", "DELETE FROM organizations WHERE id = $1"} {
			_, _ = pool.Exec(bg, sql, f.org.ID)
		}
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = ANY($1)", []int64{f.boss.ID, f.gone.ID})
	})

	d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: f.org.ID, Name: "Yazılım", AiEnabled: true})
	f.must(err)
	p, err := q.CreateWorkProject(ctx, db.CreateWorkProjectParams{OrganizationID: f.org.ID, OwnerDepartmentID: d.ID, Key: "RT", Name: "Retention", Privacy: "internal"})
	f.must(err)
	f.project = p.ID
	org, gone, boss := f.org.ID, f.gone.ID, f.boss.ID
	f.exec("UPDATE work_projects SET created_by = $2 WHERE organization_id = $1", org, gone)
	f.exec("INSERT INTO work_project_members (organization_id, project_id, user_id, role, added_by) VALUES ($1, $2, $3, 'manager', $4)", org, p.ID, boss, gone)
	f.exec("INSERT INTO work_roles (organization_id, department_id, name, permissions, created_by) VALUES ($1, $2, 'R', '{view}', $3)", org, d.ID, gone)
	f.exec("INSERT INTO work_sprints (organization_id, project_id, name, start_date, end_date, created_by) VALUES ($1, $2, 'S', '2026-01-01', '2026-01-14', $3)", org, p.ID, gone)
	f.exec("INSERT INTO work_milestones (organization_id, project_id, name, created_by) VALUES ($1, $2, 'M', $3)", org, p.ID, gone)
	f.exec("INSERT INTO work_goals (organization_id, name, created_by) VALUES ($1, 'G', $2)", org, gone)
	f.exec(`WITH p AS (INSERT INTO work_pages (organization_id, project_id, title, created_by) VALUES ($1, $2, 'W', $3) RETURNING organization_id, id)
		INSERT INTO work_page_versions (organization_id, page_id, version, title, body, saved_by) SELECT organization_id, id, 1, 'W', '', $3 FROM p`, org, p.ID, gone)
	f.exec("INSERT INTO automation_rules (organization_id, work_project_id, name, trigger_event, conditions, actions, created_by) VALUES ($1, $2, 'A', 'work.task.created', '{\"all\":[]}', '[]', $3)", org, p.ID, gone)
	f.task = f.addTask()
	f.exec("INSERT INTO work_task_dispatches (organization_id, task_id, department_id, dispatched_by, ended_by, ended_at, end_reason) SELECT $1, id, $2, $3, $3, now(), 'withdrawn' FROM work_tasks WHERE organization_id = $1", org, d.ID, gone)
	f.exec("INSERT INTO work_break_glass (organization_id, user_id, reason, starts_at, expires_at, revoked_at, revoked_by) VALUES ($1, $2, 'Uzun bir gerekçe', now() - interval '2 hours', now() - interval '1 hour', now(), $2)", org, gone)
	f.exec(`INSERT INTO work_access_requests (organization_id, project_uuid, project_id, user_id, role, duration_days, reason, status, decided_at, decided_by, decision_reason)
		VALUES ($1, $2, $3, $4, 'viewer', 3, 'Uzun bir gerekçe', 'rejected', now(), $5, 'Hayır')`, org, p.Uuid, p.ID, boss, gone)
	f.exec("INSERT INTO work_access_requests (organization_id, project_uuid, project_id, user_id, role, duration_days, reason) VALUES ($1, $2, $3, $4, 'viewer', 3, 'Bekleyen bir talep')", org, p.Uuid, p.ID, boss)
	var thread, direct, notice, contact, account int64
	f.must(pool.QueryRow(ctx, "INSERT INTO internal_threads (organization_id, kind, title, created_by) VALUES ($1, 'channel', 'Kanal', $2) RETURNING id", org, gone).Scan(&thread))
	f.must(pool.QueryRow(ctx, "INSERT INTO internal_threads (organization_id, kind, title, created_by) VALUES ($1, 'group', 'Grup', $2) RETURNING id", org, gone).Scan(&direct))
	f.exec("INSERT INTO work_channels (organization_id, thread_id, project_id) VALUES ($1, $2, $3)", org, thread, p.ID)
	for _, by := range []int64{gone, boss} {
		f.exec(`INSERT INTO work_chat_reviews (organization_id, thread_id, requested_by, reason, range_from, range_to, duration_hours, status, decided_at, decided_by, expires_at, revoked_at, revoked_by, created_at)
			VALUES ($1, $2, $3, 'Uzun bir gerekçe', now() - interval '3 days', now() - interval '2 days', 1, 'approved', now() - interval '2 hours', $4, now() - interval '1 hour', now() - interval '1 hour', $4, now() - interval '1 day')`,
			org, thread, by, boss+gone-by)
	}
	f.exec("INSERT INTO work_channel_reads (organization_id, thread_id, user_id) VALUES ($1, $2, $3)", org, thread, gone)
	for _, id := range []int64{thread, direct} {
		f.exec("INSERT INTO internal_messages (organization_id, thread_id, sender_id, body, client_id) VALUES ($1, $2, $3, 'Merhaba', gen_random_uuid())", org, id, gone)
	}
	f.must(pool.QueryRow(ctx, "INSERT INTO work_privacy_notices (organization_id, audience, version, title, body, published_by) VALUES ($1, 'employee', 1, 'M', 'M', $2) RETURNING id", org, gone).Scan(&notice))
	f.exec("INSERT INTO work_privacy_reads (organization_id, notice_id, user_id) VALUES ($1, $2, $3)", org, notice, gone)
	f.must(pool.QueryRow(ctx, "INSERT INTO contacts (organization_id, name, email) VALUES ($1, 'Müşteri', $2) RETURNING id", org, "c-"+suffix+"@example.test").Scan(&contact))
	f.must(pool.QueryRow(ctx, "INSERT INTO work_portal_accounts (organization_id, contact_id, email, created_by) VALUES ($1, $2, $3, $4) RETURNING id", org, contact, "c-"+suffix+"@example.test", gone).Scan(&account))
	f.exec("INSERT INTO work_project_customers (organization_id, project_id, email, token_hash, expires_at, invited_by) VALUES ($1, $2, $3, $4, now() + interval '1 day', $5)", org, p.ID, "c-"+suffix+"@example.test", uuid.NewString(), gone)
	conversation := f.count("INSERT INTO conversations (organization_id, number, contact_id, channel_type, source) VALUES ($1, 1, $2, 'email', 'inbound') RETURNING id", org, contact)
	f.exec("INSERT INTO work_requests (conversation_id, organization_id, project_id, linked_by) VALUES ($1, $2, $3, $4)", conversation, org, p.ID, gone)
	// The code map (CF-292).
	f.exec("INSERT INTO work_code_settings (organization_id, enabled, updated_by) VALUES ($1, true, $2)", org, gone)
	f.exec("INSERT INTO work_code_repositories (organization_id, project_id, provider, repository, created_by) VALUES ($1, $2, 'github', 'acme/shop', $3)", org, p.ID, gone)
	module := f.count("INSERT INTO work_code_modules (organization_id, project_id, name, source) VALUES ($1, $2, 'Faturalama', 'manual') RETURNING id", org, p.ID)
	f.exec("INSERT INTO work_task_code_modules (organization_id, task_id, module_id, set_by) SELECT $1, id, $2, $3 FROM work_tasks WHERE organization_id = $1", org, module, gone)
	f.exec("INSERT INTO work_request_code_modules (organization_id, conversation_id, module_id, set_by) VALUES ($1, $2, $3, $4)", org, conversation, module, gone)
	// The pre-analysis (CF-293).
	f.exec("INSERT INTO work_pre_analysis_settings (organization_id, project_id, enabled, updated_by) VALUES ($1, $2, true, $3)", org, p.ID, gone)
	f.exec("INSERT INTO work_pre_analyses (organization_id, conversation_id, project_id, status, edited_by) VALUES ($1, $2, $3, 'ready', $4)", org, conversation, p.ID, gone)
	// The morning summary (CF-296).
	f.exec("INSERT INTO work_morning_summary_settings (organization_id, enabled, updated_by) VALUES ($1, true, $2)", org, gone)
	// The night agent (CF-295).
	f.exec("INSERT INTO work_night_agent_settings (organization_id, project_id, updated_by) VALUES ($1, $2, $3)", org, p.ID, gone)
	// Overdue task notices (CF-297).
	f.exec("INSERT INTO work_overdue_settings (organization_id, enabled, updated_by) VALUES ($1, true, $2)", org, gone)
	f.exec("INSERT INTO work_alerts (organization_id, rule, broken_seq, acknowledged_at, acknowledged_by) VALUES ($1, 'broken_chain', 1, now(), $2)", org, gone)

	f.exec(`WITH v AS (INSERT INTO work_access_reviews (organization_id, period, created_at, due_at) VALUES ($1, '2026-01-01', now() - interval '14 days', now()) RETURNING organization_id, id)
		INSERT INTO work_access_review_people (organization_id, review_id, user_id, reviewed_at, reviewed_by) SELECT organization_id, id, $2, now(), $3 FROM v`, org, boss, gone)

	// What gone did, in both logs.
	entry := audit.Entry{Actor: audit.User(gone), Action: "work.tasks.created", Resource: "work.tasks", ResourceUUID: f.task, Payload: map[string]any{"key": "RT-1"}}
	f.must(pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return audit.Append(ctx, q.WithTx(tx), org, entry) }))
	rec.Record(orgctx.WithOrganizationID(ctx, org), &gone, entry.Action, entry.Resource, &entry.ResourceUUID, entry.Payload, nil)
	return f
}

func (f *retention) must(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}

func (f *retention) exec(sql string, args ...any) {
	f.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		f.Fatalf("%s: %v", sql, err)
	}
}

func (f *retention) count(sql string, args ...any) (n int64) {
	f.Helper()
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		f.Fatalf("%s: %v", sql, err)
	}
	return n
}

// addTask adds a task with a comment that mentions gone and was edited, a time
// entry and a file, all by gone.
func (f *retention) addTask() uuid.UUID {
	f.Helper()
	ctx := context.Background()
	item := func(kind string) (id int64) {
		return f.count("SELECT min(id) FROM work_config_items WHERE organization_id = $1 AND kind = $2", f.org.ID, kind)
	}
	t, err := f.q.CreateWorkTask(ctx, db.CreateWorkTaskParams{OrganizationID: f.org.ID, ProjectID: f.project, Title: "Gizli başlık", Description: "Gizli açıklama", StatusID: item("status"), PriorityID: item("priority")})
	f.must(err)
	org, gone := f.org.ID, f.gone.ID
	f.exec("UPDATE work_tasks SET created_by = $2 WHERE id = $1", t.ID, gone)
	comment := f.count("INSERT INTO work_comments (organization_id, task_id, author_user_id, body) VALUES ($1, $2, $3, 'Yorum') RETURNING id", org, t.ID, gone)
	f.exec("INSERT INTO work_comment_mentions (organization_id, comment_id, user_id) VALUES ($1, $2, $3)", org, comment, gone)
	f.exec("INSERT INTO work_comment_edits (organization_id, comment_id, previous_body) VALUES ($1, $2, 'Eski')", org, comment)
	f.exec("INSERT INTO work_task_mentions (organization_id, task_id, user_id) VALUES ($1, $2, $3)", org, t.ID, gone)
	f.exec("INSERT INTO work_time_entries (organization_id, project_id, task_id, user_id, started_at, ended_at, manual) VALUES ($1, $2, $3, $4, now() - interval '1 hour', now(), true)", org, f.project, t.ID, gone)
	key := "files/" + t.Uuid.String()
	f.must(f.store.Upload(ctx, storage.File{Body: bytes.NewReader([]byte("x")), Size: 1, ContentType: "text/plain", Filename: "x"}, key))
	f.exec("INSERT INTO attachments (organization_id, uploaded_by, owner_type, owner_id, filename, content_type, size_bytes, sha256, object_key) VALUES ($1, $2, 'work_task', $3, 'kimlik.txt', 'text/plain', 1, 'x', $4)", org, gone, t.Uuid, key)
	return t.Uuid
}

func (f *retention) save(in model.RetentionPeriods) model.Retention {
	f.Helper()
	out, _, err := f.svc.Save(context.Background(), f.org.ID, f.boss.ID, f.org.Uuid, in)
	f.must(err)
	return out
}

// announced saves the periods and moves the clock to the day of the run.
func (f *retention) announced(in model.RetentionPeriods) {
	f.Helper()
	f.save(in)
	f.must(f.run.Announce(context.Background(), f.org.ID))
	f.exec("UPDATE work_retention_policies SET next_run_at = now(), notified_at = now() - interval '7 days' WHERE organization_id = $1", f.org.ID)
}

func (f *retention) destroy() model.DestructionReport {
	f.Helper()
	done, err := f.run.Destroy(context.Background(), f.org.ID)
	if err != nil || !done {
		f.Fatalf("destroy = %v, %v", done, err)
	}
	list, _, err := f.svc.Reports(context.Background(), f.org.ID, 10, 0)
	f.must(err)
	return list[0]
}

func (f *retention) intact(when string, records int64) {
	f.Helper()
	v, err := f.q.VerifyWorkAudit(context.Background(), f.org.ID)
	if err != nil || v.BrokenSeq != 0 || v.Checked != records {
		f.Errorf("%s: audit log = %+v, %v, want %d records", when, v, err, records)
	}
}

func dayCount(n int32) *int32 { return &n }

// An old message with a newer reply keeps the thread: it loses its text, the
// reply stays, and it is not counted again (TMS-40).
func TestRetentionKeepsNewerReplies(t *testing.T) {
	f := newRetention(t)
	ctx, org := context.Background(), f.org.ID
	f.exec("UPDATE internal_messages SET created_at = now() - interval '31 days' WHERE organization_id = $1", org)
	f.exec("INSERT INTO internal_messages (organization_id, thread_id, sender_id, body, client_id, parent_id) SELECT $1, m.thread_id, m.sender_id, 'Yanıt', gen_random_uuid(), m.id FROM internal_messages m JOIN internal_threads h ON h.id = m.thread_id WHERE m.organization_id = $1 AND h.kind = 'channel'", org)
	f.exec("INSERT INTO attachments (organization_id, owner_type, owner_id, filename, content_type, size_bytes, sha256, object_key) SELECT $1, 'chat_message', m.uuid, 'eski.txt', 'text/plain', 1, 'x', 'files/chat' FROM internal_messages m JOIN internal_threads h ON h.id = m.thread_id WHERE m.organization_id = $1 AND h.kind = 'channel' AND m.parent_id IS NULL", org)
	policy := model.RetentionPeriods{ChannelMessageDays: dayCount(30)}
	f.save(policy)
	f.announced(policy)
	if r := f.destroy(); r.Destroyed != (model.RetentionCounts{ChannelMessages: 1}) {
		t.Fatalf("report = %+v", r.Destroyed)
	}
	const channel = "SELECT count(*) FROM internal_messages m JOIN internal_threads h ON h.id = m.thread_id WHERE m.organization_id = $1 AND h.kind = 'channel' AND "
	if f.count(channel+"m.parent_id IS NULL AND m.body = '' AND m.deleted_at IS NOT NULL", org) != 1 || f.count(channel+"m.body = 'Yanıt'", org) != 1 {
		t.Fatal("the message must be emptied and the reply kept")
	}
	if f.count("SELECT count(*) FROM attachments WHERE organization_id = $1 AND owner_type = 'chat_message'", org) != 0 {
		t.Fatal("the files of the old message must be destroyed")
	}
	if done, err := f.run.Destroy(ctx, org); done || err != nil {
		t.Fatalf("nothing is left to destroy: %v, %v", done, err)
	}
}

// The whole cycle: nothing without a policy or a notice, only what is old
// enough, a report with the right numbers after a failure, an intact log.
func TestRetentionRun(t *testing.T) {
	f, other := newRetention(t), newRetention(t)
	ctx, org := context.Background(), f.org.ID
	old := func(f *retention) {
		f.exec("UPDATE work_tasks SET deleted_at = now() - interval '31 days' WHERE organization_id = $1", f.org.ID)
		f.exec("UPDATE work_break_glass SET starts_at = starts_at - interval '31 days', expires_at = expires_at - interval '31 days' WHERE organization_id = $1", f.org.ID)
		f.exec("UPDATE work_access_requests SET decided_at = now() - interval '31 days' WHERE organization_id = $1 AND status <> 'pending'", f.org.ID)
		f.exec("UPDATE internal_messages SET created_at = now() - interval '31 days' WHERE organization_id = $1", f.org.ID)
		f.exec("UPDATE work_chat_reviews SET decided_at = now() - interval '32 days', expires_at = now() - interval '31 days' WHERE organization_id = $1 AND requested_by = $2", f.org.ID, f.gone.ID)
	}
	old(f)
	old(other)
	young := f.addTask()
	f.exec("UPDATE work_tasks SET deleted_at = now() - interval '29 days' WHERE uuid = $1", young)
	live := f.addTask()
	// One old and one recent entry on the live task, and a file deleted alone.
	f.exec("INSERT INTO work_time_entries (organization_id, project_id, task_id, user_id, started_at, ended_at, manual) SELECT $1, project_id, id, $3, now() - interval '32 days', now() - interval '31 days', true FROM work_tasks WHERE uuid = $2", org, live, f.gone.ID)
	f.exec("INSERT INTO attachments (organization_id, owner_type, owner_id, filename, content_type, size_bytes, sha256, object_key, deleted_at) VALUES ($1, 'work_task', $2, 'eski.txt', 'text/plain', 1, 'x', 'files/none', now() - interval '31 days')", org, live)
	f.exec("INSERT INTO internal_messages (organization_id, thread_id, sender_id, body, client_id) SELECT $1, id, created_by, 'Yeni', gen_random_uuid() FROM internal_threads WHERE organization_id = $1 AND kind = 'channel'", org)

	if done, err := f.run.Destroy(ctx, org); done || err != nil {
		t.Fatalf("without a policy: %v, %v", done, err)
	}
	all := model.RetentionPeriods{DeletedTaskDays: dayCount(30), TimeEntryDays: dayCount(30), AccessRecordDays: dayCount(30), ChannelMessageDays: dayCount(30)}
	p := f.save(all)
	// Counted for the day of the run: by then the task of 29 days is due too.
	want := model.RetentionCounts{DeletedTasks: 2, TaskFiles: 3, TimeEntries: 1, AccessRecords: 3, ChannelMessages: 1}
	if p.Due != want {
		t.Errorf("due = %+v, want %+v", p.Due, want)
	}
	f.exec("UPDATE work_retention_policies SET next_run_at = now() WHERE organization_id = $1", org)
	if done, err := f.run.Destroy(ctx, org); done || err != nil {
		t.Fatalf("without a notice: %v, %v", done, err)
	}
	if list, err := f.q.WorkRetentionToNotify(ctx); err != nil || !slices.Contains(list, org) {
		t.Errorf("not announced: %v, %v", list, err)
	}
	f.must(f.run.Announce(ctx, org))
	f.must(f.run.Announce(ctx, org)) // once is enough
	if n := f.count("SELECT count(*) FROM work_retention_policies WHERE organization_id = $1 AND next_run_at BETWEEN now() + interval '6 days' AND now() + interval '7 days'", org); n != 1 {
		t.Error("the notice does not put the run off to seven days later")
	}
	if done, err := f.run.Destroy(ctx, org); done || err != nil {
		t.Fatalf("before the day: %v, %v", done, err)
	}
	f.exec("UPDATE work_retention_policies SET next_run_at = now() WHERE organization_id = $1", org)
	if list, err := f.q.WorkRetentionDue(ctx); err != nil || !slices.Contains(list, org) {
		t.Errorf("not due: %v, %v", list, err)
	}

	// The storage fails, then only the rest is done and counted.
	f.store.down = true
	if done, err := f.run.Destroy(ctx, org); done || err == nil {
		t.Fatalf("with the storage down: %v, %v", done, err)
	}
	if n := f.count("SELECT count(*) FROM work_tasks WHERE organization_id = $1 AND purged_at IS NOT NULL", org); n != 0 {
		t.Error("tasks are gone although their files are not")
	}
	f.store.down = false
	// A period that is turned off meanwhile is respected.
	paused := all
	paused.ChannelMessageDays = nil
	f.save(paused)
	r := f.destroy()
	want = model.RetentionCounts{DeletedTasks: 1, TaskFiles: 2, TimeEntries: 1, AccessRecords: 3}
	if r.Destroyed != want || r.FinishedAt == nil || r.Periods.ChannelMessageDays == nil {
		t.Errorf("report = %+v, want %+v", r, want)
	}
	if ok, err := f.store.Exists(ctx, "files/"+f.task.String()); ok || err != nil {
		t.Errorf("the file is still there: %v, %v", ok, err)
	}
	for what, c := range map[string]struct {
		want int64
		sql  string
	}{
		"emptied tasks":      {1, "SELECT count(*) FROM work_tasks WHERE organization_id = $1 AND purged_at IS NOT NULL AND title = '-' AND description = '' AND created_by IS NULL"},
		"other tasks":        {2, "SELECT count(*) FROM work_tasks WHERE organization_id = $1 AND purged_at IS NULL AND title = 'Gizli başlık'"},
		"comments":           {2, "SELECT count(*) FROM work_comments WHERE organization_id = $1"},
		"comment edits":      {2, "SELECT count(*) FROM work_comment_edits WHERE organization_id = $1"},
		"time entries":       {2, "SELECT count(*) FROM work_time_entries WHERE organization_id = $1"},
		"files":              {2, "SELECT count(*) FROM attachments WHERE organization_id = $1 AND object_key <> '' AND filename = 'kimlik.txt'"},
		"pending requests":   {1, "SELECT count(*) FROM work_access_requests WHERE organization_id = $1 AND status = 'pending'"},
		"access records":     {1, "SELECT (SELECT count(*) FROM work_access_requests WHERE organization_id = $1) + (SELECT count(*) FROM work_break_glass WHERE organization_id = $1)"},
		"chat reviews":       {1, "SELECT count(*) FROM work_chat_reviews WHERE organization_id = $1"},
		"messages":           {3, "SELECT count(*) FROM internal_messages WHERE organization_id = $1"},
		"next run":           {1, "SELECT count(*) FROM work_retention_policies WHERE organization_id = $1 AND notified_at IS NULL AND next_run_at BETWEEN now() + interval '179 days' AND now() + interval '185 days'"},
		"completed events":   {1, "SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.retention.completed'"},
		"scheduled events":   {1, "SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.retention.scheduled'"},
		"numbers in the log": {1, "SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.retention.completed' AND actor_type = 'system' AND (payload ->> 'task_files')::int = 2"},
	} {
		if n := f.count(c.sql, org); n != c.want {
			t.Errorf("%s = %d, want %d", what, n, c.want)
		}
	}
	f.intact("after the run", 5) // created, two saves, notice, run

	// Channels are next; the group chat is not work management.
	f.announced(all)
	if r := f.destroy(); r.Destroyed != (model.RetentionCounts{ChannelMessages: 1}) {
		t.Errorf("second report = %+v", r.Destroyed)
	}
	if n := f.count("SELECT count(*) FROM internal_messages m JOIN internal_threads h ON h.id = m.thread_id WHERE m.organization_id = $1 AND h.kind = 'group'", org); n != 1 {
		t.Error("the group chat was touched")
	}

	// The number of a destroyed task is not given again.
	f.exec("DELETE FROM work_tasks WHERE organization_id = $1 AND purged_at IS NULL", org)
	next := f.addTask()
	if n := f.count("SELECT number FROM work_tasks WHERE uuid = $1", next); n != 2 {
		t.Errorf("next number = %d, want 2", n)
	}

	// Nothing of this reached the other organization.
	if n := other.count("SELECT (SELECT count(*) FROM work_tasks WHERE organization_id = $1 AND purged_at IS NULL) + (SELECT count(*) FROM internal_messages WHERE organization_id = $1) + (SELECT count(*) FROM work_break_glass WHERE organization_id = $1)", other.org.ID); n != 4 {
		t.Errorf("rows of the other organization = %d, want 4", n)
	}
	if list, total, err := other.svc.Reports(ctx, other.org.ID, 10, 0); err != nil || total != 0 || len(list) != 0 {
		t.Errorf("reports of the other organization: %v, %d, %v", list, total, err)
	}
}

// One organization that fails does not keep the others from being processed.
func TestRetentionJob(t *testing.T) {
	bad, good := newRetention(t), newRetention(t)
	for _, f := range []*retention{bad, good} {
		f.exec("UPDATE work_tasks SET deleted_at = now() - interval '31 days' WHERE organization_id = $1", f.org.ID)
		f.announced(model.RetentionPeriods{DeletedTaskDays: dayCount(30)})
	}
	key := "files/" + good.task.String()
	bad.must(bad.store.Upload(context.Background(), storage.File{Body: bytes.NewReader([]byte("x")), Size: 1, ContentType: "text/plain", Filename: "x"}, key))
	bad.store.broken = "files/" + bad.task.String()
	if n, err := bad.run.Run(context.Background()); n != 1 || err == nil {
		t.Errorf("run = %d, %v, want 1 finished and an error", n, err)
	}
	if n := bad.count("SELECT count(*) FROM work_destruction_reports WHERE organization_id = $1 AND finished_at IS NULL", bad.org.ID); n != 1 {
		t.Error("the failed run is not left open")
	}
	if n := good.count("SELECT count(*) FROM work_destruction_reports WHERE organization_id = $1 AND deleted_tasks = 1 AND finished_at IS NOT NULL", good.org.ID); n != 1 {
		t.Error("the other organization was not processed")
	}
}

// Every column that points to the person is found in the schema, so a new one
// has to be added to AnonymizeWorkRecords.
func TestRetentionAnonymizes(t *testing.T) {
	f := newRetention(t)
	ctx, org, gone := context.Background(), f.org.ID, f.gone.ID
	var other int64
	f.must(f.pool.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Other') RETURNING id", "other-"+uuid.NewString()[:8]).Scan(&other))
	t.Cleanup(func() { _, _ = f.pool.Exec(context.Background(), "DELETE FROM organizations WHERE id = $1", other) })
	f.must(f.q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: other, UserID: gone}))
	d, err := f.q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: other, Name: "Yazılım", AiEnabled: true})
	f.must(err)
	f.exec("INSERT INTO work_roles (organization_id, department_id, name, permissions, created_by) VALUES ($1, $2, 'R', '{view}', $3)", other, d.ID, gone)

	rows, err := f.pool.Query(ctx, `SELECT k.conrelid::regclass::text, a.attname::text FROM pg_constraint k
		JOIN pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = ANY(k.conkey) AND a.attname <> 'organization_id'
		WHERE k.contype = 'f' AND k.confrelid IN ('users'::regclass, 'organization_members'::regclass)
		  AND k.conrelid::regclass::text LIKE 'work\_%' AND k.conrelid <> 'work_departures'::regclass`)
	f.must(err)
	columns, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Table, Column string }])
	f.must(err)
	filled := map[string]bool{}
	for _, c := range columns {
		filled[c.Table+"."+c.Column] = f.count("SELECT count(*) FROM "+c.Table+" WHERE organization_id = $1 AND "+c.Column+" = $2", org, gone) > 0
	}
	for name, ok := range filled {
		// These go with the membership.
		if !ok && !slices.Contains([]string{"work_project_members.user_id", "work_tasks.assignee_user_id", "work_access_requests.user_id", "work_access_review_people.user_id", "work_task_views.owner_user_id", "work_pages.owner_user_id",
			"work_mcp_approvals.requested_by", "work_mcp_approvals.decided_by"}, name) {
			t.Errorf("%s is new: add it to AnonymizeWorkRecords and to newRetention", name)
		}
	}

	f.must2(f.q.DeleteOrganizationMember(ctx, db.DeleteOrganizationMemberParams{OrganizationID: org, UserID: gone}))
	periods := model.RetentionPeriods{DepartedMemberDays: dayCount(30)}
	f.announced(periods)
	if r := f.destroy(); r.Destroyed != (model.RetentionCounts{}) {
		t.Fatalf("too early: %+v", r)
	}
	f.exec("UPDATE work_departures SET left_at = now() - interval '31 days' WHERE organization_id = $1", org)
	f.exec("UPDATE work_retention_policies SET next_run_at = now(), notified_at = now() WHERE organization_id = $1", org)
	if r := f.destroy(); r.Destroyed != (model.RetentionCounts{DepartedMembers: 1}) {
		t.Fatalf("report = %+v", r)
	}

	for _, c := range columns {
		if n := f.count("SELECT count(*) FROM "+c.Table+" WHERE organization_id = $1 AND "+c.Column+" = $2", org, gone); n != 0 {
			t.Errorf("%s.%s still names the person", c.Table, c.Column)
		}
	}
	for what, c := range map[string]struct {
		want int64
		sql  string
	}{
		"files":            {0, "SELECT count(*) FROM attachments WHERE organization_id = $1 AND uploaded_by = $2"},
		"activity":         {0, "SELECT count(*) FROM activity_events WHERE organization_id = $1 AND actor_user_id = $2"},
		"channel messages": {0, "SELECT count(*) FROM internal_messages m JOIN internal_threads h ON h.id = m.thread_id WHERE h.kind = 'channel' AND m.organization_id = $1 AND $2 IN (m.sender_id, h.created_by)"},
		"group chat":       {1, "SELECT count(*) FROM internal_messages m JOIN internal_threads h ON h.id = m.thread_id WHERE h.kind = 'group' AND m.organization_id = $1 AND m.sender_id = $2"},
		"audit log":        {1, "SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND actor_id = $2"},
	} {
		if n := f.count(c.sql, org, gone); n != c.want {
			t.Errorf("%s = %d, want %d", what, n, c.want)
		}
	}
	if n := f.count("SELECT count(*) FROM work_roles WHERE organization_id = $1 AND created_by = $2", other, gone); n != 1 {
		t.Error("the other organization lost the person")
	}
	if u, err := f.q.GetUserByID(ctx, gone); err != nil || u.Status != "active" || u.Name != "gone" {
		t.Errorf("the account changed: %+v, %v", u, err)
	}
	// Their time still counts, for nobody in particular.
	task, err := f.q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: f.task})
	f.must(err)
	sums, err := f.q.SumWorkTimeByUser(ctx, db.SumWorkTimeByUserParams{OrganizationID: org, ProjectID: task.ProjectID})
	if err != nil || len(sums) != 1 || sums[0].Seconds != 3600 || sums[0].UserUuid == f.gone.Uuid || sums[0].UserName != "Silinmiş kullanıcı" {
		t.Errorf("time = %+v, %v", sums, err)
	}

	// The audit log keeps the id and shows no name; the activity of the task
	// shows neither.
	names := func() (string, string) {
		t.Helper()
		list, err := f.q.ListWorkAuditEvents(ctx, db.ListWorkAuditEventsParams{OrganizationID: org, Actions: []string{"work.tasks.created"}, LimitCount: 1})
		f.must(err)
		if list[0].UserUuid.Bytes != f.gone.Uuid || list[0].ActorEmail != "" || list[0].ActorSurname != "" {
			t.Errorf("audit actor = %+v", list[0])
		}
		seen, err := f.q.ListWorkTaskActivity(ctx, db.ListWorkTaskActivityParams{OrganizationID: org, TaskUuid: f.task, ShowProject: true, LimitCount: 1})
		f.must(err)
		return list[0].ActorName, seen[0].ActorName.String
	}
	if a, b := names(); a != "Silinmiş kullanıcı" || b != "" {
		t.Errorf("names = %q, %q", a, b)
	}

	// Somebody who comes back is not named in the old records, and can leave again.
	f.must(f.q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: org, UserID: gone}))
	if a, b := names(); a != "Silinmiş kullanıcı" || b != "" {
		t.Errorf("names after coming back = %q, %q", a, b)
	}
	if n := f.count("SELECT count(*) FROM work_departures WHERE organization_id = $1 AND left_at IS NOT NULL", org); n != 0 {
		t.Error("a member is waiting to be anonymized")
	}
	f.must2(f.q.DeleteOrganizationMember(ctx, db.DeleteOrganizationMemberParams{OrganizationID: org, UserID: gone}))
	if n := f.count("SELECT count(*) FROM work_departures WHERE organization_id = $1 AND user_id = $2 AND left_at IS NOT NULL AND anonymized_at IS NOT NULL", org, gone); n != 1 {
		t.Error("leaving again is not noted")
	}
	f.intact("after anonymizing", 5) // created, save, notice, two runs
}

func (f *retention) must2(_ any, err error) {
	f.Helper()
	f.must(err)
}

// Whatever ends a membership notes when; coming back takes it back.
func TestWorkDepartures(t *testing.T) {
	f := newRetention(t)
	ctx, org, gone := context.Background(), f.org.ID, f.gone.ID
	member := db.SCIMMemberParams{OrganizationID: org, UserID: gone}
	noted := func() int64 {
		t.Helper()
		return f.count("SELECT count(*) FROM work_departures WHERE organization_id = $1 AND user_id = $2 AND left_at = (SELECT max(left_at) FROM work_departures WHERE organization_id = $1)", org, gone)
	}
	for what, leave := range map[string]func() error{
		"removed or left": func() error {
			_, err := f.q.DeleteOrganizationMember(ctx, db.DeleteOrganizationMemberParams{OrganizationID: org, UserID: gone})
			return err
		},
		"scim": func() error {
			return f.q.SCIMRemoveMember(ctx, db.SCIMRemoveMemberParams{OrganizationID: org, UserID: gone})
		},
		"account erased": func() error {
			return f.q.AccountDeletionPurgeOrganization(ctx, db.AccountDeletionPurgeOrganizationParams{OrganizationID: org, UserID: gone})
		},
	} {
		if noted() != 0 {
			t.Fatalf("%s: a member is noted as gone", what)
		}
		f.must(leave())
		if noted() != 1 {
			t.Errorf("%s: not noted", what)
		}
		f.must(f.q.SCIMMember(ctx, member))
	}

	// Somebody without records in work management gets no anonymous account.
	idle, err := f.q.CreateUser(ctx, db.CreateUserParams{Email: "idle-" + uuid.NewString() + "@example.test", PasswordHash: "x", Name: "idle", Status: "active"})
	f.must(err)
	f.must(f.q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: org, UserID: idle.ID}))
	f.must2(f.q.DeleteOrganizationMember(ctx, db.DeleteOrganizationMemberParams{OrganizationID: org, UserID: idle.ID}))
	f.exec("UPDATE work_departures SET left_at = now() - interval '31 days' WHERE organization_id = $1", org)
	f.announced(model.RetentionPeriods{DepartedMemberDays: dayCount(30)})
	last := f.count("SELECT max(id) FROM users")
	if r := f.destroy(); r.Destroyed.DepartedMembers != 1 {
		t.Errorf("report = %+v", r)
	}
	if n := f.count("SELECT count(*) FROM users WHERE id > $1 AND email LIKE 'deleted-%@deleted.invalid' AND created_at > now() - interval '1 minute' AND NOT EXISTS (SELECT 1 FROM work_time_entries e WHERE e.user_id = users.id) AND NOT EXISTS (SELECT 1 FROM work_roles e WHERE e.created_by = users.id)", last); n != 0 {
		t.Errorf("%d anonymous accounts for nothing", n)
	}

	// Deleting the user or the organization must not fail on the note.
	f.must(f.q.SCIMMember(ctx, db.SCIMMemberParams{OrganizationID: org, UserID: idle.ID}))
	f.exec("DELETE FROM users WHERE id = $1", idle.ID)
	f.exec("DELETE FROM organizations WHERE id = $1", org)
	if n := f.count("SELECT count(*) FROM work_departures WHERE organization_id = $1", org); n != 0 {
		t.Error("notes of a deleted organization")
	}
}

func TestRetentionRoutes(t *testing.T) {
	f, other := newRetention(t), newRetention(t)
	scopes, ids := orgResolver{}, userLoader{f.boss.Uuid: f.boss.ID}
	for name, org := range map[string]db.Organization{"a": f.org, "b": other.org} {
		sc := orgctx.Scope{ID: org.ID, UUID: org.Uuid, Name: "R", Status: orgctx.StatusActive, MemberRole: orgctx.RoleMember, Permissions: []string{rbac.PermTenantWorkAccess}}
		scopes[name+"/member"] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}
		scopes[name+"/admin"] = sc
	}
	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	f.must(err)
	token, _, err := tokens.IssueAccess(jwt.AccessInput{UserID: f.boss.Uuid})
	f.must(err)
	stepped := false
	stepUp := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !stepped {
				response.StepUpRequired(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.org.ID: true, other.org.ID: true}})
	work.RegisterRetentionRoutes(mux, svc, handler.NewRetention(f.svc, activity.NewRecorder(f.q, nil)), tokens, ids, scopes, stepUp)
	send := func(want int, method, path, org, body string, out any) {
		t.Helper()
		req := httptest.NewRequest(method, "/v1/work/retention"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s as %s = %d, want %d: %s", method, path, org, rr.Code, want, rr.Body.String())
		}
		if out != nil {
			f.must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{out}))
		}
	}
	checkAudit(t, f.org.ID)

	send(403, "GET", "", "a/member", "", nil)
	send(403, "GET", "/reports", "a/member", "", nil)
	stepped = true
	send(403, "PUT", "", "a/member", `{}`, nil)
	stepped = false
	send(403, "PUT", "", "a/admin", `{"time_entry_days":30}`, nil)
	stepped = true
	for _, body := range []string{`{"time_entry_days":29}`, `{"time_entry_days":36501}`, `{"time_entry_days":"30"}`, `{"unknown":30}`} {
		send(400, "PUT", "", "a/admin", body, nil)
	}
	var got model.Retention
	send(200, "GET", "", "a/admin", "", &got)
	if got != (model.Retention{}) {
		t.Errorf("before saving: %+v", got)
	}

	put := func(body string) model.Retention {
		t.Helper()
		var out model.Retention
		send(200, "PUT", "", "a/admin", body, &out)
		return out
	}
	told := func() {
		t.Helper()
		f.exec("UPDATE work_retention_policies SET notified_at = now(), next_run_at = now() + interval '2 days' WHERE organization_id = $1", f.org.ID)
	}
	week := func(r model.Retention) bool {
		return r.NextRunAt != nil && r.NotifiedAt == nil && r.NextRunAt.After(time.Now().AddDate(0, 0, 6)) && r.NextRunAt.Before(time.Now().AddDate(0, 0, 8))
	}
	if r := put(`{"time_entry_days":100}`); !week(r) || *r.Periods.TimeEntryDays != 100 || r.Periods.DeletedTaskDays != nil {
		t.Errorf("first period: %+v", r)
	}
	told()
	if r := put(`{"time_entry_days":200}`); r.NotifiedAt == nil {
		t.Errorf("a longer period is announced again: %+v", r)
	}
	if r := put(`{"time_entry_days":150}`); !week(r) {
		t.Errorf("a shorter period is not announced: %+v", r)
	}
	told()
	if r := put(`{"time_entry_days":150,"deleted_task_days":30}`); !week(r) {
		t.Errorf("a new period is not announced: %+v", r)
	}
	put(`{"time_entry_days":150,"deleted_task_days":30}`) // no change, no record
	if r := put(`{}`); r.NextRunAt != nil || r.NotifiedAt != nil {
		t.Errorf("turned off: %+v", r)
	}
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.retention.updated'", f.org.ID); n != 5 {
		t.Errorf("changes in the log = %d, want 5", n)
	}

	f.exec("INSERT INTO work_destruction_reports (organization_id, finished_at, deleted_tasks) VALUES ($1, now(), 3)", f.org.ID)
	var page struct {
		Items []model.DestructionReport
		Total int
	}
	send(200, "GET", "/reports", "a/admin", "", &page)
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].Destroyed.DeletedTasks != 3 {
		t.Errorf("reports = %+v", page)
	}
	send(200, "GET", "/reports", "b/admin", "", &page)
	if page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("reports of another organization = %+v", page)
	}
}
