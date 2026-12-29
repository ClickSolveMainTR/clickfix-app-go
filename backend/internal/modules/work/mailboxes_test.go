package work_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
)

type oneAddress struct{}

func (oneAddress) EmailAddress(context.Context, int64, int64) (string, error) {
	return "destek@example.test", nil
}

// mailFixture adds the e-mail inboxes of TMS-48. veli may read channels and
// izinsiz has no permission on them; the others manage them.
type mailFixture struct {
	*requestFixture
	enabled map[int64]bool
}

func newMailFixture(t *testing.T) *mailFixture {
	f := &mailFixture{requestFixture: newRequestFixture(t)}
	f.enabled = map[int64]bool{f.orgs["a"]: true, f.orgs["b"]: true}
	read, manage := rbac.PermTenantChannelsRead, rbac.PermTenantChannelsManage
	ids, perms := userLoader{}, map[int64][]string{}
	for name, more := range map[string][]string{"owner": {read, manage}, "ali": {read, manage}, "disi": {read, manage}, "veli": {read}, "izinsiz": {}} {
		u := f.users[name]
		ids[u.Uuid], perms[u.ID] = u.ID, append([]string{rbac.PermTenantWorkAccess}, more...)
	}
	resolver := requestResolver{orgs: map[string]int64{"a": f.orgs["a"], "b": f.orgs["b"]}, perms: perms}
	svc := usecase.New(stubEntitlements{enabled: f.enabled})
	projects := usecase.NewProjects(f.pool, f.q, f.access, f.access)
	work.RegisterMailboxRoutes(f.mux, svc, handler.NewMailboxes(usecase.NewMailboxes(projects, oneAddress{}), activity.NewRecorder(f.q, nil)), f.tokens, ids, resolver)
	f.inbox.WithOpenedHook(usecase.NewMailboxRouter(svc))
	return f
}

func (f *mailFixture) mailbox(org string) channels.Instance {
	f.t.Helper()
	inst := channels.Instance{OrganizationID: f.orgs[org], Type: channels.TypeEmail, Name: "Destek", Status: "active"}
	f.must(f.pool.QueryRow(f.ctx, "INSERT INTO channel_instances (organization_id, channel_type, name, external_id) VALUES ($1, 'email', 'Destek', $2) RETURNING id, uuid",
		f.orgs[org], uuid.NewString()).Scan(&inst.ID, &inst.UUID))
	return inst
}

// mail delivers a message and returns its conversation.
func (f *mailFixture) mail(inst channels.Instance, id, thread string) db.Conversation {
	f.t.Helper()
	return f.mailFrom(inst, id, thread, true)
}

func (f *mailFixture) mailFrom(inst channels.Instance, id, thread string, verified bool) db.Conversation {
	f.t.Helper()
	return f.mailBy(inst, "musteri@example.test", id, thread, verified)
}

func (f *mailFixture) mailBy(inst channels.Instance, from, id, thread string, verified bool) db.Conversation {
	f.t.Helper()
	_, err := f.inbox.Receive(f.ctx, inst, channels.WebhookResult{Messages: []channels.InboundMessage{{
		ExternalID: id, ThreadID: thread, Subject: "Yazıcı", Text: "Çalışmıyor", Kind: "email", At: time.Now(),
		From: channels.Sender{ExternalID: from, Email: from, Name: "Müşteri", Verified: verified},
	}}})
	f.must(err)
	var conv int64
	f.must(f.pool.QueryRow(f.ctx, "SELECT conversation_id FROM messages WHERE organization_id = $1 AND channel_instance_id = $2 AND external_id = $3", inst.OrganizationID, inst.ID, id).Scan(&conv))
	c, err := f.q.GetConversationByID(f.ctx, db.GetConversationByIDParams{OrganizationID: inst.OrganizationID, ID: conv})
	f.must(err)
	return c
}

// invite leaves an open invitation.
func (f *mailFixture) invite(p db.WorkProject, email string) {
	f.t.Helper()
	f.exec("INSERT INTO work_project_customers (organization_id, project_id, email, token_hash, expires_at) VALUES ($1, $2, $3, $4, now() - interval '1 day')",
		p.OrganizationID, p.ID, email, uuid.NewString())
}

func (f *mailFixture) requestProject(conv db.Conversation) (id int64) {
	f.t.Helper()
	f.must(f.pool.QueryRow(f.ctx, "SELECT COALESCE((SELECT project_id FROM work_requests WHERE conversation_id = $1), 0)", conv.ID).Scan(&id))
	return id
}

func TestMailboxes(t *testing.T) {
	f := newMailFixture(t)
	org := f.orgs["a"]
	checkAudit(t, org, "work.requests.received", "work.requests.received", "work.requests.waiting")
	one := f.project("a", "ONE", map[string]string{"owner": authz.Manager, "ali": authz.Manager, "veli": authz.Viewer})
	two := f.project("a", "TWO", map[string]string{"owner": authz.Manager, "disi": authz.Manager})
	foreign := f.project("b", "FOR", map[string]string{"owner": authz.Manager})
	f.invite(one, "musteri@example.test")
	f.invite(two, "musteri@example.test")
	inst, other := f.mailbox("a"), f.mailbox("b")
	type obj = map[string]any
	path := "/v1/work/mailboxes/" + inst.UUID.String()
	call := func(want int, as, method, path string, in any) (out model.Mailbox) {
		t.Helper()
		f.send(want, f.user(as), "a", method, path, in, &out)
		return out
	}
	code := func(want int, code, as string, in any) {
		t.Helper()
		if body := f.send(want, f.user(as), "a", http.MethodPut, path, in, nil); !strings.Contains(body, code) {
			t.Errorf("put %v = %s, want %s", in, body, code)
		}
	}
	to := func(p db.WorkProject) obj { return obj{"project_uuid": p.Uuid} }

	// Without a target mail is just in the inbox.
	first := f.mail(inst, "<1@x>", "<1@x>")
	if f.requestProject(first) != 0 {
		t.Error("mail of an inbox without a project was linked")
	}

	// Who may change it, and to what.
	call(403, "veli", http.MethodPut, path, to(one))
	call(403, "izinsiz", http.MethodGet, path, nil)
	call(404, "ali", http.MethodPut, path, to(two))
	call(404, "owner", http.MethodPut, path, to(foreign))
	call(404, "owner", http.MethodGet, "/v1/work/mailboxes/"+other.UUID.String(), nil)
	call(404, "owner", http.MethodPut, "/v1/work/mailboxes/"+f.inboxes["a"].String(), to(one)) // not e-mail
	call(400, "owner", http.MethodPut, path, obj{"department_uuid": uuid.New()})
	call(400, "owner", http.MethodPut, path, obj{"project_uuid": one.Uuid, "department_uuid": uuid.New()})
	if got := call(200, "ali", http.MethodPut, path, to(one)); got.Project == nil || got.Project.UUID != one.Uuid || got.Hidden {
		t.Fatalf("mailbox = %+v", got)
	}
	call(200, "ali", http.MethodPut, path, to(one)) // again: no change
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.mailboxes.routed'", org); n != 1 {
		t.Errorf("audit records = %d, want 1", n)
	}
	if got := call(200, "disi", http.MethodGet, path, nil); !got.Hidden || got.Project != nil {
		t.Errorf("a hidden project is named: %+v", got)
	}
	code(409, "WORK_MAILBOX_LINKED", "disi", to(two))
	code(409, "WORK_MAILBOX_LINKED", "disi", obj{})

	var list struct{ Items []model.ProjectMailbox }
	f.send(200, f.user("veli"), "a", http.MethodGet, "/v1/work/projects/"+one.Uuid.String()+"/mailboxes", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Address != "destek@example.test" || list.Items[0].UUID != inst.UUID {
		t.Errorf("inboxes = %+v", list.Items)
	}
	f.send(404, f.user("disi"), "a", http.MethodGet, "/v1/work/projects/"+one.Uuid.String()+"/mailboxes", nil, nil)

	// Mail that opens a conversation is a request, once; what was there stays.
	request := f.mail(inst, "<2@x>", "<2@x>")
	if f.requestProject(request) != one.ID {
		t.Fatal("the mail did not become a request of the project")
	}
	if again := f.mail(inst, "<2@x>", "<2@x>"); again.ID != request.ID {
		t.Error("a repeated delivery opened another conversation")
	}
	if reply := f.mail(inst, "<3@x>", "<2@x>"); reply.ID != request.ID {
		t.Error("a reply opened another conversation")
	}
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.requests.received' AND actor_type = 'system' AND resource_uuid = $2", org, request.Uuid); n != 1 {
		t.Errorf("audit records = %d, want 1", n)
	}
	if n := f.count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.request.created' AND payload::text LIKE '%' || $2 || '%'", org, request.Uuid.String()); n != 1 {
		t.Errorf("events = %d, want 1", n)
	}
	f.mail(inst, "<1b@x>", "<1@x>")
	if f.requestProject(first) != 0 {
		t.Error("a reply linked an older conversation")
	}

	// A forged sender opens no request, not even by writing again; the mail is
	// in the inbox (TMS-49), and in the waiting box (TMS-50).
	forged := f.mailFrom(inst, "<f1@x>", "<f1@x>", false)
	f.mail(inst, "<f2@x>", "<f1@x>")
	if f.requestProject(forged) != 0 {
		t.Error("mail of an unproven sender became a request")
	}
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND resource_uuid = $2 AND action <> 'work.requests.waiting'", org, forged.Uuid); n != 0 {
		t.Errorf("audit records of a forged mail = %d", n)
	}

	// A request that was taken out stays out when the customer answers.
	f.exec("DELETE FROM work_requests WHERE conversation_id = $1", request.ID)
	f.mail(inst, "<4@x>", "<2@x>")
	if f.requestProject(request) != 0 {
		t.Error("a reply linked the conversation again")
	}

	// Nothing is lost with an archived project or without the module.
	f.exec("UPDATE work_projects SET archived_at = now() WHERE id = $1", one.ID)
	if f.requestProject(f.mail(inst, "<5@x>", "<5@x>")) != 0 {
		t.Error("an archived project took a request")
	}
	f.exec("UPDATE work_projects SET archived_at = NULL WHERE id = $1", one.ID)
	f.enabled[org] = false
	if f.requestProject(f.mail(inst, "<6@x>", "<6@x>")) != 0 {
		t.Error("linked without the module")
	}
	f.enabled[org] = true

	// Another project, out of an archived one, then a department, then neither.
	f.exec("UPDATE work_projects SET archived_at = now() WHERE id = $1", one.ID)
	call(200, "owner", http.MethodPut, path, to(two))
	code(409, "PROJECT_ARCHIVED", "owner", to(one))
	if f.requestProject(f.mail(inst, "<7@x>", "<7@x>")) != two.ID {
		t.Error("the mail did not follow the inbox to its new project")
	}
	d, err := f.q.CreateDepartment(f.ctx, db.CreateDepartmentParams{OrganizationID: org, Name: "Muhasebe", AiEnabled: true})
	f.must(err)
	if got := call(200, "owner", http.MethodPut, path, obj{"department_uuid": d.Uuid}); got.Department == nil || got.Department.UUID != d.Uuid || got.Project != nil {
		t.Errorf("mailbox = %+v", got)
	}
	conv := f.mail(inst, "<8@x>", "<8@x>")
	if conv.DepartmentID.Int64 != d.ID || conv.DepartmentSource.String != "rule" || !conv.DepartmentRoutedAt.Valid || f.requestProject(conv) != 0 {
		t.Errorf("department = %v %v %v", conv.DepartmentID, conv.DepartmentSource, conv.DepartmentRoutedAt)
	}
	if got := call(200, "owner", http.MethodPut, path, obj{}); got.Department != nil || got.Project != nil {
		t.Errorf("mailbox = %+v", got)
	}
	if conv := f.mail(inst, "<9@x>", "<9@x>"); conv.DepartmentID.Valid {
		t.Error("the inbox still routes to the department")
	}
}
