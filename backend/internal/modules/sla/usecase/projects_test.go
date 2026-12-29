package usecase_test

import (
	"context"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sla"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sla/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/businesshours"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
)

func (f *fixture) policy(t *testing.T, name string, first int32, hours *uuid.UUID) (int64, uuid.UUID) {
	t.Helper()
	p, err := f.svc.CreatePolicy(context.Background(), f.org, model.PolicyInput{
		Name: name, BusinessHoursUUID: hours, Conditions: model.Conditions{ChannelTypes: []string{"email"}}, // matches no widget chat
		Targets: []model.Target{{Priority: "normal", FirstResponseMinutes: &first}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return scalar(t, f.pool, "SELECT id FROM sla_policies WHERE uuid = $1", p.UUID), p.UUID
}

func (f *fixture) department(t *testing.T, name string, policy *uuid.UUID) int64 {
	t.Helper()
	return scalar(t, f.pool, "INSERT INTO departments (organization_id, name, sla_policy_id) VALUES ($1, $2, $3) RETURNING id", f.org, name, policy)
}

func (f *fixture) project(t *testing.T, key string, owner int64) int64 {
	t.Helper()
	return scalar(t, f.pool, "INSERT INTO work_projects (organization_id, owner_department_id, key, name) VALUES ($1, $2, $3, $3) RETURNING id", f.org, owner, key)
}

func (f *fixture) request(t *testing.T, conversation, project int64) {
	t.Helper()
	f.exec(t, "INSERT INTO work_requests (conversation_id, organization_id, project_id) VALUES ($1, $2, $3)", conversation, f.org, project)
}

// policyName is the name of the policy that counts, empty without one.
func (f *fixture) policyName(t *testing.T, conversation uuid.UUID) string {
	t.Helper()
	out, err := f.svc.ConversationSLA(context.Background(), f.org, conversation)
	if err != nil {
		t.Fatal(err)
	}
	if out.Policy == nil {
		return ""
	}
	return out.Policy.Name
}

// TestProjectPolicyOrder covers TMS-52: the project counts first, then the
// department of the conversation, then the one that owns the project.
func TestProjectPolicyOrder(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	gold, _ := f.policy(t, "Altın", 60, nil)
	_, standard := f.policy(t, "Standart", 480, nil)
	_, owners := f.policy(t, "Sahip", 240, nil)
	contract, _ := f.policy(t, "Sözleşme", 30, nil)
	support, bare := f.department(t, "Destek", &standard), f.department(t, "Boş", nil)
	owner := f.department(t, "Yazılım", &owners)
	project := f.project(t, "ACM", owner)
	id, u := f.conversation(t, "widget", "normal", f.now)
	company := scalar(t, f.pool, "INSERT INTO companies (organization_id, name, sla_policy_id) VALUES ($1, 'Acme', $2) RETURNING id", f.org, contract)

	want := func(step, name string) {
		t.Helper()
		if err := f.svc.Sync(ctx, f.org, id, f.now); err != nil {
			t.Fatal(err)
		}
		if got := f.policyName(t, u); got != name {
			t.Errorf("%s: policy %q, want %q", step, got, name)
		}
	}
	want("no project", "")
	f.request(t, id, project)
	want("owner of the project", "Sahip")
	f.exec(t, "UPDATE conversations SET company_id = $2 WHERE id = $1", id, company)
	want("owner before the company", "Sahip")
	f.exec(t, "UPDATE conversations SET department_id = $2 WHERE id = $1", id, bare)
	want("a department of its own, without a policy", "Sözleşme")
	f.exec(t, "UPDATE conversations SET department_id = $2 WHERE id = $1", id, support)
	want("department", "Standart")
	f.exec(t, "UPDATE work_projects SET sla_policy_id = $2 WHERE id = $1", project, gold)
	want("project", "Altın")
	if d, err := f.svc.FirstResponseTarget(ctx, f.org, id); err != nil || d == nil || *d != time.Hour { // what the customer is told
		t.Errorf("first response target = %v, %v", d, err)
	}
	if n := scalar(t, f.pool, "SELECT department_id FROM conversations WHERE id = $1", id); n != support {
		t.Errorf("the department changed to %d", n)
	}
	f.exec(t, "UPDATE conversations SET priority = 'urgent' WHERE id = $1", id)
	want("no targets for the priority", "")
	f.exec(t, "UPDATE conversations SET priority = 'normal' WHERE id = $1", id)
	f.exec(t, "UPDATE sla_policies SET is_active = FALSE WHERE id = $1", gold)
	want("switched off", "Standart")
	f.exec(t, "UPDATE sla_policies SET is_active = TRUE WHERE id = $1", gold)
	want("on again", "Altın")
	f.exec(t, "DELETE FROM sla_policies WHERE id = $1", gold)
	want("deleted", "Standart")
	if n := scalar(t, f.pool, "SELECT COUNT(*) FROM work_projects WHERE id = $1 AND sla_policy_id IS NULL", project); n != 1 {
		t.Error("the project keeps a deleted policy")
	}
}

// TestProjectPolicyHolidays: the time of a project policy stands still outside
// working hours and on holidays.
func TestProjectPolicyHolidays(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	// 28 October 2026 is a half day until 13:00 and the 29th is a holiday.
	created := time.Date(2026, 10, 28, 9, 30, 0, 0, time.UTC) // 12:30 in Istanbul
	f.now = created
	day := businesshours.Day{Open: "09:00", Close: "18:00"}
	hours, err := f.svc.CreateBusinessHours(ctx, f.org, model.BusinessHoursInput{Name: "Mesai", WorkingHours: businesshours.Week{
		"mon": day, "tue": day, "wed": day, "thu": day, "fri": day, "sat": {Closed: true}, "sun": {Closed: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	gold, _ := f.policy(t, "Altın", 60, &hours.UUID)
	project := f.project(t, "ACM", f.department(t, "Destek", nil))
	f.exec(t, "UPDATE work_projects SET sla_policy_id = $2 WHERE id = $1", project, gold)
	id, u := f.conversation(t, "widget", "normal", created)
	f.request(t, id, project)
	if err := f.svc.Sync(ctx, f.org, id, created); err != nil {
		t.Fatal(err)
	}
	out, err := f.svc.ConversationSLA(ctx, f.org, u)
	if err != nil {
		t.Fatal(err)
	}
	// 30 minutes on the 28th, the rest on Friday morning.
	if m := metric(t, out, "first_response"); m.DueAt == nil || !m.DueAt.Equal(time.Date(2026, 10, 30, 6, 30, 0, 0, time.UTC)) {
		t.Errorf("due at %v, want 30 October 09:30 in Istanbul", m.DueAt)
	}
}

// TestOwnerDepartmentHours: a request without a department also takes the
// working hours of the department that owns the project.
func TestOwnerDepartmentHours(t *testing.T) {
	f := setup(t)
	created := time.Date(2026, 11, 11, 7, 0, 0, 0, time.UTC) // Wednesday 10:00 in Istanbul
	f.now = created
	_, own := f.policy(t, "Sahip", 60, nil)
	owner := f.department(t, "Destek", &own)
	f.exec(t, `UPDATE departments SET timezone = 'Europe/Istanbul', working_hours = '{"days": [{"day": "wed", "open": true, "start": "14:00", "end": "18:00"}]}' WHERE id = $1`, owner)
	id, u := f.conversation(t, "widget", "normal", created)
	f.request(t, id, f.project(t, "ACM", owner))
	if err := f.svc.Sync(context.Background(), f.org, id, created); err != nil {
		t.Fatal(err)
	}
	out, err := f.svc.ConversationSLA(context.Background(), f.org, u)
	if err != nil {
		t.Fatal(err)
	}
	m := metric(t, out, "first_response")
	if m.DueAt == nil || !m.DueAt.Equal(time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)) || m.RemainingSeconds != 3600 {
		t.Errorf("first response = %+v, want 15:00 in Istanbul with the hour left", m)
	}
}

// TestProjectEventsMoveTheClocks: linking a request and changing the project
// reach the open conversations.
func TestProjectEventsMoveTheClocks(t *testing.T) {
	f := setup(t)
	gold, _ := f.policy(t, "Altın", 60, nil)
	_, standard := f.policy(t, "Standart", 480, nil)
	project := f.project(t, "ACM", f.department(t, "Destek", nil))
	f.exec(t, "UPDATE work_projects SET sla_policy_id = $2 WHERE id = $1", project, gold)
	id, u := f.conversation(t, "widget", "normal", f.now)
	send := func(name, entity string, entityID int64, changed ...string) {
		t.Helper()
		key := uuid.New()
		ev, err := events.NewDomain(name, f.org, events.WorkPayload{EntityUUID: key, ChangedFields: changed})
		if err != nil {
			t.Fatal(err)
		}
		if err := sla.EventConsumer(f.svc).Handle(context.Background(), ev.WithEntity(entity, &entityID, &key)); err != nil {
			t.Fatal(err)
		}
	}
	want := func(step, name string) {
		t.Helper()
		if got := f.policyName(t, u); got != name {
			t.Errorf("%s: policy %q, want %q", step, got, name)
		}
	}
	f.request(t, id, project)
	send(events.WorkRequestCreated, "work_request", id)
	want("linked", "Altın")
	f.exec(t, "UPDATE work_projects SET sla_policy_id = (SELECT id FROM sla_policies WHERE uuid = $2) WHERE id = $1", project, standard)
	send(events.WorkProjectUpdated, "work_project", project, "name")
	want("another change of the project", "Altın")
	send(events.WorkProjectUpdated, "work_project", project, "sla_policy")
	want("another policy", "Standart")
	f.exec(t, "DELETE FROM work_requests WHERE conversation_id = $1", id)
	send(events.WorkRequestRemoved, "work_request", id)
	want("unlinked", "")
}
