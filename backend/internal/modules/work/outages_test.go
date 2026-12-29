package work_test

import (
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
)

// One outage opens one request, and the recovery is noted on it (TMS-59).
func TestWorkOutageRequests(t *testing.T) {
	f := newRequestFixture(t)
	org, owner := f.orgs["a"], f.users["owner"].ID
	p := f.project("a", "KSN", map[string]string{"owner": "manager"})
	contact := f.contact("a", "İzleme", 0)
	projects := usecase.NewProjects(f.pool, f.q, f.access, f.access)
	outages := usecase.NewOutages(projects, usecase.New(stubEntitlements{enabled: map[int64]bool{org: true}}))
	outages.SetInbox(f.inbox)

	var monitor uuid.UUID
	f.must(f.pool.QueryRow(f.ctx, `WITH e AS (
		INSERT INTO work_project_environments (organization_id, project_id, name, kind) VALUES ($1, $2, 'Canlı', 'prod') RETURNING id)
		INSERT INTO work_environment_monitors (organization_id, project_id, environment_id, provider, external_name, last_up)
		SELECT $1, $2, e.id, 'uptime_kuma', 'Web', false FROM e RETURNING uuid`, org, p.ID).Scan(&monitor))
	handle := func(name string, up bool) {
		t.Helper()
		f.exec("UPDATE work_environment_monitors SET last_up = $2 WHERE uuid = $1", monitor, up)
		f.must(outages.Handle(f.ctx, events.New(name).WithTenant(org).WithEntity("work_monitor", nil, &monitor)))
	}
	requests := func() int {
		return f.count("SELECT count(*) FROM work_requests WHERE organization_id = $1 AND project_id = $2", org, p.ID)
	}

	handle(events.WorkMonitorDown, false)
	if n := requests(); n != 0 {
		t.Fatalf("requests while off = %d, want 0", n)
	}
	setting, err := outages.Put(f.ctx, org, owner, p.Uuid, model.OutageSettingInput{InboxUUID: f.inboxes["a"], ContactUUID: contact.Uuid})
	if err != nil || setting == nil || setting.ContactUUID != contact.Uuid {
		t.Fatalf("turn on = (%+v, %v)", setting, err)
	}
	if _, err := outages.Put(f.ctx, org, owner, p.Uuid, model.OutageSettingInput{InboxUUID: f.inboxes["b"], ContactUUID: contact.Uuid}); err == nil {
		t.Fatal("inbox of another organization was accepted")
	}

	handle(events.WorkMonitorDown, false)
	handle(events.WorkMonitorDown, false)
	if n := requests(); n != 1 {
		t.Fatalf("requests of one outage = %d, want 1", n)
	}
	notes := func() int {
		return f.count("SELECT count(*) FROM messages m JOIN work_requests r ON r.organization_id = m.organization_id AND r.conversation_id = m.conversation_id WHERE r.project_id = $1 AND m.kind = 'note' AND m.private", p.ID)
	}
	handle(events.WorkMonitorUp, true)
	handle(events.WorkMonitorUp, true)
	if n := notes(); n != 2 {
		t.Fatalf("notes = %d, want the outage and one recovery", n)
	}
	handle(events.WorkMonitorDown, false)
	if n := requests(); n != 2 {
		t.Fatalf("requests of the next outage = %d, want 2", n)
	}
	f.must(outages.Delete(f.ctx, org, owner, p.Uuid))
}
