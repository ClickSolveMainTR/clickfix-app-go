package work_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
)

// TestProjectSLA covers the SLA setting of a project (TMS-52): who sees and
// changes it, what can be chosen, isolation, event and audit.
func TestProjectSLA(t *testing.T) {
	f := newRequestFixture(t)
	org := f.orgs["a"]
	checkAudit(t, org)
	const get, put = http.MethodGet, http.MethodPut
	type obj = map[string]any
	p := f.project("a", "SUP", map[string]string{"owner": authz.Manager, "ali": authz.Editor, "veli": authz.Viewer})
	path := "/v1/work/projects/" + p.Uuid.String() + "/sla-policy"
	policy := func(org, name string, active bool) (id uuid.UUID) {
		t.Helper()
		f.must(f.pool.QueryRow(f.ctx, "INSERT INTO sla_policies (organization_id, name, is_active) VALUES ($1, $2, $3) RETURNING uuid", f.orgs[org], name, active).Scan(&id))
		return id
	}
	gold, off, foreign := policy("a", "Altın", true), policy("a", "Eski", false), policy("b", "Yabancı", true)
	read := func(as string) (out model.ProjectSLA) {
		t.Helper()
		f.send(200, f.user(as), "a", get, path, nil, &out)
		return out
	}
	set := func(id any) (out model.ProjectSLA) {
		t.Helper()
		f.send(200, f.user("owner"), "a", put, path, obj{"policy_uuid": id}, &out)
		return out
	}
	refuse := func(want int, code, as string, id any) {
		t.Helper()
		if body := f.send(want, f.user(as), "a", put, path, obj{"policy_uuid": id}, nil); !strings.Contains(body, code) {
			t.Errorf("put by %s = %s, want %s", as, body, code)
		}
	}

	if got := read("owner"); got.Policy != nil || got.HasHours || len(got.Options) != 1 || got.Options[0].UUID != gold {
		t.Errorf("before = %+v", got)
	}
	refuse(400, "policy_uuid", "owner", off)
	refuse(400, "policy_uuid", "owner", foreign)
	refuse(400, "policy_uuid", "owner", uuid.New())
	refuse(403, "", "ali", gold)
	refuse(404, "", "disi", gold)
	f.send(404, f.user("disi"), "a", get, path, nil, nil)

	if got := set(gold); got.Policy == nil || got.Policy.UUID != gold || !got.Policy.IsActive {
		t.Errorf("after = %+v", got)
	}
	set(gold) // no change
	if got := read("veli"); got.Policy == nil || got.Policy.Name != "Altın" || len(got.Options) != 0 {
		t.Errorf("a viewer sees %+v", got)
	}
	f.exec("INSERT INTO business_hours (organization_id, name, is_default) VALUES ($1, 'Mesai', TRUE)", org)
	f.exec("UPDATE sla_policies SET is_active = FALSE WHERE uuid = $1", gold)
	if got := read("owner"); got.Policy == nil || got.Policy.IsActive || !got.HasHours || len(got.Options) != 0 {
		t.Errorf("switched off = %+v", got)
	}
	f.exec("UPDATE work_projects SET archived_at = now() WHERE id = $1", p.ID)
	refuse(409, "PROJECT_ARCHIVED", "owner", nil)
	f.exec("UPDATE work_projects SET archived_at = NULL WHERE id = $1", p.ID)
	if got := set(nil); got.Policy != nil {
		t.Errorf("taken away = %+v", got)
	}
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.projects.sla_policy_set'", org); n != 2 {
		t.Errorf("audit records = %d, want 2", n)
	}
	if n := f.count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.project.updated' AND payload::text LIKE '%sla_policy%'", org); n != 2 {
		t.Errorf("events = %d, want 2", n)
	}
}
