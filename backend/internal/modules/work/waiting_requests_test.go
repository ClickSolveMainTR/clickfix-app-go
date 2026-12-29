package work_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/jackc/pgx/v5/pgtype"
)

// TestWaitingRequests covers TMS-50: whose mail waits, who sees it, approving,
// turning down, merging and splitting, isolation, events and audit.
func TestWaitingRequests(t *testing.T) {
	f := newMailFixture(t)
	org := f.orgs["a"]
	checkAudit(t, org, append(slices.Repeat([]string{"work.requests.waiting"}, 8), "work.requests.received", "work.requests.received")...)
	one := f.project("a", "ONE", map[string]string{"owner": authz.Manager, "ali": authz.Editor, "veli": authz.Viewer})
	two := f.project("a", "TWO", map[string]string{"owner": authz.Manager})
	inst := f.mailbox("a")
	f.must(f.q.SetWorkMailbox(f.ctx, db.SetWorkMailboxParams{OrganizationID: org, ChannelInstanceID: inst.ID, ProjectID: pgtype.Int8{Int64: one.ID, Valid: true}}))
	const get, put, del = http.MethodGet, http.MethodPut, http.MethodDelete
	at := func(c db.Conversation) string { return "/v1/work/requests/" + c.Uuid.String() }
	link := func(want int, as, method, path string, in any) (out model.RequestLink) {
		t.Helper()
		f.send(want, f.user(as), "a", method, path, in, &out)
		return out
	}
	path := "/v1/work/projects/" + one.Uuid.String() + "/waiting-requests"
	type page struct {
		Items []model.WaitingRequest
		Total int
	}
	list := func(as string) (out page) {
		t.Helper()
		f.send(200, f.user(as), "a", get, path, nil, &out)
		return out
	}
	waits := func(c db.Conversation) (reason string) {
		t.Helper()
		f.must(f.pool.QueryRow(f.ctx, "SELECT COALESCE((SELECT reason FROM work_waiting_requests WHERE conversation_id = $1), '')", c.ID).Scan(&reason))
		return reason
	}
	events := func(name string, c db.Conversation) int {
		t.Helper()
		return f.count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = $2 AND payload::text LIKE '%' || $3 || '%'", org, name, c.Uuid.String())
	}
	to := map[string]any{"project_uuid": one.Uuid}

	// An invited address does not wait, however it is written; others do, and
	// so does an invited one that anybody may have written.
	f.invite(one, "ayse@example.test")
	f.invite(two, "baska@example.test")
	if c := f.mailBy(inst, "Ayse@Example.test", "<1@x>", "<1@x>", true); f.requestProject(c) != one.ID || waits(c) != "" {
		t.Error("the mail of an invited customer waits")
	}
	stranger := f.mailBy(inst, "baska@example.test", "<2@x>", "<2@x>", true)
	forged := f.mailBy(inst, "ayse@example.test", "<3@x>", "<3@x>", false)
	if f.requestProject(stranger) != 0 || waits(stranger) != model.WaitingUninvited || events("work.request.waiting", stranger) != 1 {
		t.Errorf("uninvited: waits = %q", waits(stranger))
	}
	if f.requestProject(forged) != 0 || waits(forged) != model.WaitingUnverified {
		t.Errorf("unverified: waits = %q", waits(forged))
	}
	f.mailBy(inst, "baska@example.test", "<2@x>", "<2@x>", true)  // delivered again
	f.mailBy(inst, "baska@example.test", "<2b@x>", "<2@x>", true) // a reply

	// A customer whose portal account was closed is not invited any more.
	closed := f.contact("a", "Kapalı", 0)
	account, err := f.q.CreateWorkPortalAccount(f.ctx, db.CreateWorkPortalAccountParams{OrganizationID: org, ContactID: closed.ID, Email: "kapali@example.test", Role: "own"})
	f.must(err)
	f.invite(one, "kapali@example.test")
	f.exec("UPDATE work_project_customers SET account_id = $1, accepted_at = now() WHERE organization_id = $2 AND email = 'kapali@example.test'", account.ID, org)
	if c := f.mailBy(inst, "kapali@example.test", "<4@x>", "<4@x>", true); f.requestProject(c) != one.ID {
		t.Error("the mail of a customer waits")
	}
	f.exec("UPDATE work_portal_accounts SET status = 'disabled' WHERE id = $1", account.ID)
	disabled := f.mailBy(inst, "kapali@example.test", "<5@x>", "<5@x>", true)
	if waits(disabled) != model.WaitingUninvited {
		t.Error("the mail of a closed account does not wait")
	}

	// It needs the project and the conversation, as requests do.
	f.exec("UPDATE conversations SET assignee_user_id = $2 WHERE id = $1", disabled.ID, f.users["owner"].ID)
	if got := list("owner"); got.Total != 3 || len(got.Items) != 3 || got.Items[2].UUID != stranger.Uuid || got.Items[2].Email != "baska@example.test" ||
		got.Items[2].Reason != model.WaitingUninvited || got.Items[2].Preview == "" || got.Items[2].Subject != "Yazıcı" {
		t.Errorf("waiting = %+v", got)
	}
	var first page
	f.send(200, f.user("owner"), "a", get, path+"?limit=1", nil, &first)
	if first.Total != 3 || len(first.Items) != 1 || first.Items[0].UUID != disabled.Uuid {
		t.Errorf("first = %+v", first)
	}
	if got := list("veli"); got.Total != 2 {
		t.Errorf("veli sees %d, want 2", got.Total)
	}
	link(404, "disi", get, path, nil)
	link(403, "izinsiz", get, path, nil)
	link(404, "owner", get, "/v1/work/projects/"+f.project("b", "FOR", map[string]string{"owner": authz.Manager}).Uuid.String()+"/waiting-requests", nil)
	if got := link(200, "ali", get, at(stranger), nil); got.Waiting == nil || got.Waiting.Project.UUID != one.Uuid || got.Waiting.Reason != model.WaitingUninvited || !got.CanEdit || got.Project != nil {
		t.Errorf("link = %+v", got)
	}
	if got := link(200, "veli", get, at(stranger), nil); got.Waiting == nil || got.CanEdit {
		t.Errorf("link of a viewer = %+v", got)
	}
	if got := link(200, "disi", get, at(stranger), nil); got.Waiting != nil || got.CanEdit {
		t.Errorf("a hidden project is named: %+v", got)
	}

	// Approving makes it a request.
	link(403, "veli", put, at(stranger), to)
	link(404, "disi", put, at(stranger), to)
	if got := link(200, "ali", put, at(stranger), to); got.Project == nil || got.Project.UUID != one.Uuid || got.Waiting != nil {
		t.Errorf("approved = %+v", got)
	}
	if waits(stranger) != "" || events("work.request.created", stranger) != 1 {
		t.Error("an approved mail still waits, or has no event")
	}
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.requests.approved' AND resource_uuid = $2 AND payload->>'reason' = 'uninvited'", org, stranger.Uuid); n != 1 {
		t.Errorf("audit records = %d, want 1", n)
	}
	if body := f.send(409, f.user("ali"), "a", del, at(stranger)+"/waiting", nil, nil); !strings.Contains(body, "WORK_REQUEST_CHANGED") {
		t.Errorf("turned down after the approval: %s", body)
	}

	// Turning down leaves the conversation as it is; answers do not bring it back.
	link(403, "veli", del, at(forged)+"/waiting", nil)
	link(404, "disi", del, at(forged)+"/waiting", nil)
	link(404, "ali", del, at(disabled)+"/waiting", nil) // somebody else's conversation
	f.send(404, f.user("owner"), "b", del, at(forged)+"/waiting", nil, nil)
	link(200, "ali", del, at(forged)+"/waiting", nil)
	link(404, "ali", del, at(forged)+"/waiting", nil)
	if c := f.mailBy(inst, "ayse@example.test", "<3b@x>", "<3@x>", false); c.ID != forged.ID || c.Status != "open" || waits(c) != "" || f.requestProject(c) != 0 {
		t.Errorf("after turning down: %+v", c)
	}
	if events("work.request.rejected", forged) != 1 {
		t.Error("no event for a rejected mail")
	}

	// An archived project decides nothing.
	f.exec("UPDATE work_projects SET archived_at = now() WHERE id = $1", one.ID)
	if got := link(200, "owner", get, at(disabled), nil); got.Waiting == nil || got.CanEdit {
		t.Errorf("link of an archived project = %+v", got)
	}
	link(409, "owner", del, at(disabled)+"/waiting", nil)
	f.exec("UPDATE work_projects SET archived_at = NULL WHERE id = $1", one.ID)

	// Merges and splits take the place along; a request never waits.
	actor := convusecase.Actor{ID: f.users["owner"].ID, UUID: f.users["owner"].Uuid}
	merge := func(into, from db.Conversation) {
		t.Helper()
		_, err := f.inbox.Merge(f.ctx, org, actor, into.Uuid, from.Uuid)
		f.must(err)
	}
	next := func(id string) db.Conversation {
		t.Helper()
		return f.mailBy(inst, "yeni@example.test", id, id, true)
	}
	a, b := next("<6@x>"), next("<7@x>")
	plain := f.conversation("a", closed, "Telefon", "")
	merge(plain, a)
	if waits(plain) == "" || waits(a) != "" {
		t.Error("the merge lost the waiting mail")
	}
	merge(stranger, b)
	if waits(stranger) != "" || waits(b) != "" || f.requestProject(stranger) != one.ID {
		t.Error("a request waits after a merge")
	}
	c, d := next("<8@x>"), next("<9@x>")
	link(200, "owner", put, at(c), to)
	merge(d, c)
	if waits(d) != "" || f.requestProject(d) != one.ID {
		t.Error("the merge brought a request, but the target still waits")
	}
	e := next("<10@x>")
	last := f.mailBy(inst, "yeni@example.test", "<10b@x>", "<10@x>", true)
	msg, err := f.q.GetMessageByExternal(f.ctx, db.GetMessageByExternalParams{OrganizationID: org, ChannelInstanceID: pgtype.Int8{Int64: inst.ID, Valid: true}, ExternalID: pgtype.Text{String: "<10b@x>", Valid: true}})
	f.must(err)
	child, err := f.inbox.Split(f.ctx, convusecase.SplitInput{OrganizationID: org, Actor: actor, ConversationUUID: last.Uuid, MessageUUID: msg.Uuid})
	f.must(err)
	if waits(e) == "" || waits(child) == "" {
		t.Error("half of a split does not wait")
	}

	// Without the module nothing waits, and the mail is in the inbox.
	f.enabled[org] = false
	if waits(next("<11@x>")) != "" {
		t.Error("mail waits without the module")
	}
	f.enabled[org] = true
}
