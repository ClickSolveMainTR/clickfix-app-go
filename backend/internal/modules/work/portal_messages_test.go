package work_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	attachmentsmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/model"
	channelsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/channels/usecase"
	convrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/portal"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/crypto"
	"github.com/google/uuid"
)

// sendNow delivers what the inbox queues at once.
type sendNow struct{ svc *convusecase.Service }

func (s *sendNow) EnqueueSend(ctx context.Context, org, message int64, _ time.Duration) error {
	return s.svc.Deliver(ctx, org, message, convusecase.DeliverAttempt{})
}

// TestPortalMessages covers TMS-47: a customer opens a request in the portal,
// the team answers it in the inbox and the customer reads the answer.
func TestPortalMessages(t *testing.T) {
	f := newRequestFixture(t)
	org := f.orgs["a"]
	const get, post = http.MethodGet, http.MethodPost

	// The inbox of the team, with real channels.
	box, err := crypto.NewSecretBox(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("k"), 32)))
	f.must(err)
	vault, err := channels.NewVault(box)
	f.must(err)
	registry := channels.NewRegistry()
	registry.Register(portal.New())
	chans, queue := channelsusecase.New(f.q, registry, vault), &sendNow{}
	team := convusecase.New(convrepository.New(f.pool, f.q), chans, nil).WithQueue(queue)
	queue.svc = team

	var acme int64
	f.must(f.pool.QueryRow(f.ctx, "INSERT INTO companies (organization_id, name) VALUES ($1, 'Acme') RETURNING id", org).Scan(&acme))
	p := f.project("a", "ONE", map[string]string{"owner": authz.Manager})
	other := f.project("a", "TWO", map[string]string{"owner": authz.Manager})
	base := "/v1/work/portal/" + f.slugs["a"]
	sessions, contacts := map[string]string{}, map[string]db.Contact{}
	// Ayşe and Mehmet see their own requests, Selma all of the company; Zeynep
	// is of no company.
	for name, role := range map[string]string{"ayse": "own", "mehmet": "own", "selma": "all", "zeynep": "all"} {
		company := acme
		if name == "zeynep" {
			company = 0
		}
		c := f.contact("a", name, company)
		contacts[name] = c
		var account int64
		f.must(f.pool.QueryRow(f.ctx, "INSERT INTO work_portal_accounts (organization_id, contact_id, email, role) VALUES ($1, $2, $3, 'own') RETURNING id",
			org, c.ID, name+"@musteri.test").Scan(&account))
		f.exec(`INSERT INTO work_project_customers (organization_id, project_id, email, role, token_hash, expires_at, account_id, accepted_at)
			VALUES ($1, $2, $3, $4, $5, now() + interval '1 day', $6, now())`, org, p.ID, name+"@musteri.test", role, uuid.NewString(), account)
		in := map[string]string{"email": name + "@musteri.test"}
		f.send(202, "", "", post, base+"/auth/code", in, nil)
		in["code"] = f.mail.code()
		var s model.PortalSession
		f.send(200, "", "", post, base+"/auth/verify", in, &s)
		sessions[name] = "Portal " + s.Token
	}

	type file struct{ name, content string }
	form := func(want int, as, path string, fields map[string]string, files []file, out any) string {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		if fields["key"] == "" {
			fields["key"] = uuid.NewString()
		}
		for k, v := range fields {
			f.must(w.WriteField(k, v))
		}
		for _, x := range files {
			part, err := w.CreateFormFile("files", x.name)
			f.must(err)
			_, _ = part.Write([]byte(x.content))
		}
		f.must(w.Close())
		req := httptest.NewRequest(post, path, &buf)
		req.Header.Set("Authorization", sessions[as])
		req.Header.Set("Content-Type", w.FormDataContentType())
		rr := httptest.NewRecorder()
		f.mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", as, path, rr.Code, want, rr.Body)
		}
		if out != nil {
			f.must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{out}))
		}
		return rr.Body.String()
	}
	type fields = map[string]string
	requests := base + "/projects/" + p.Uuid.String() + "/requests"
	messages := func(r model.PortalRequest) string { return base + "/requests/" + r.UUID.String() + "/messages" }
	thread := func(as string, r model.PortalRequest) []model.PortalMessage {
		t.Helper()
		var page model.PortalMessages
		f.send(200, sessions[as], "", get, messages(r), nil, &page)
		return page.Items
	}
	stored := func() int {
		return f.count("SELECT count(*) FROM attachments WHERE organization_id = $1 AND deleted_at IS NULL", org)
	}

	// She picks one of the categories of the project.
	var categories struct{ Items []model.PortalCategory }
	f.send(200, sessions["ayse"], "", get, base+"/projects/"+p.Uuid.String()+"/request-categories", nil, &categories)
	if len(categories.Items) != 3 || categories.Items[1].Name != "Hata bildirimi" {
		t.Fatalf("categories = %+v", categories.Items)
	}
	f.send(404, sessions["ayse"], "", get, base+"/projects/"+other.Uuid.String()+"/request-categories", nil, nil)

	// Opening: with a file, and only once for the same key.
	var r model.PortalRequest
	in := fields{"subject": " Ödeme ekranı ", "content": "Açılmıyor", "category_uuid": categories.Items[1].UUID.String(), "key": uuid.NewString()}
	form(201, "ayse", requests, in, []file{{"ekran.txt", "hata"}}, &r)
	if r.Subject != "Ödeme ekranı" || !r.Own || r.Category == nil || r.Category.Name != "Hata bildirimi" || r.Status.Category != model.CategoryOpen {
		t.Fatalf("request = %+v", r)
	}
	var again model.PortalRequest
	form(201, "ayse", requests, in, []file{{"ekran.txt", "hata"}}, &again)
	if again.UUID != r.UUID || stored() != 1 {
		t.Fatalf("sent twice: %v and %v, %d files", r.UUID, again.UUID, stored())
	}
	// The key of one customer means nothing for another one.
	var mehmets model.PortalRequest
	form(201, "mehmet", requests, in, nil, &mehmets)
	if mehmets.UUID == r.UUID {
		t.Fatal("two customers share a request")
	}
	if n := f.count("SELECT count(*) FROM channel_instances WHERE organization_id = $1 AND channel_type = 'portal'", org); n != 1 {
		t.Fatalf("%d portal inboxes", n)
	}
	var conv db.Conversation
	conv, err = f.q.GetConversationByUUID(f.ctx, db.GetConversationByUUIDParams{OrganizationID: org, Uuid: r.UUID})
	f.must(err)
	if conv.ChannelType != channels.TypePortal || conv.Source != "inbound" || conv.AssigneeUserID.Valid || conv.ContactID != contacts["ayse"].ID || conv.CompanyID.Int64 != acme {
		t.Fatalf("conversation = %+v", conv)
	}
	if n := f.count("SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name = 'work.request.created'", org); n != 2 {
		t.Errorf("%d events", n)
	}
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.requests.opened' AND actor_type = 'customer'", org); n != 2 {
		t.Errorf("%d audit records", n)
	}
	// The team finds it among the requests of the project.
	var link model.RequestLink
	f.send(200, f.user("owner"), "a", get, "/v1/work/requests/"+r.UUID.String(), nil, &link)
	if link.Request == nil || link.Request.ChannelType != channels.TypePortal {
		t.Fatalf("panel = %+v", link)
	}

	// The team answers, and leaves a note; she reads the answer only.
	owner := f.users["owner"]
	say := func(id uuid.UUID, text string, private bool) convusecase.Posted {
		t.Helper()
		out, err := team.Post(f.ctx, convusecase.PostInput{OrganizationID: org, ConversationUUID: id, AuthorID: owner.ID, AuthorUUID: owner.Uuid, AuthorName: "Selin", Content: text, Private: private})
		f.must(err)
		return out
	}
	say(r.UUID, "GİZLİ not", true)
	say(r.UUID, "Bakıyoruz", false)
	got := thread("ayse", r)
	if len(got) != 2 || got[0].Content != "Bakıyoruz" || got[0].Sender != model.PortalSenderSupport || got[0].SenderName != nil || len(got[0].Attachments) != 0 {
		t.Fatalf("messages = %+v", got)
	}

	// Files: read through a link, by whoever sees the message.
	if len(got[1].Attachments) != 1 || got[1].Attachments[0].Filename != "ekran.txt" || got[1].Attachments[0].SizeBytes != 4 {
		t.Fatalf("files = %+v", got[1].Attachments)
	}
	fileURL := func(r model.PortalRequest, id uuid.UUID) string {
		return base + "/requests/" + r.UUID.String() + "/attachments/" + id.String() + "/signed-url"
	}
	mine := got[1].Attachments[0].UUID
	var url attachmentsmodel.SignedURL
	f.send(200, sessions["ayse"], "", post, fileURL(r, mine), nil, &url)
	open, err := f.files.OpenSigned(f.ctx, url.URL[strings.LastIndex(url.URL, "/")+1:])
	f.must(err)
	_ = open.Body.Close()
	f.send(200, sessions["selma"], "", post, fileURL(r, mine), nil, nil)
	for _, as := range []string{"mehmet", "zeynep"} {
		f.send(404, sessions[as], "", post, fileURL(r, mine), nil, nil)
	}
	f.send(404, sessions["mehmet"], "", post, fileURL(mehmets, mine), nil, nil) // of another request
	note, err := f.files.Upload(f.ctx, attachmentsmodel.UploadInput{
		OrganizationID: org, OrganizationUUID: uuid.New(), Filename: "not.txt", Body: strings.NewReader("GİZLİ"),
		OwnerType: attachmentsmodel.OwnerMessage, OwnerID: new(say(r.UUID, "GİZLİ dosyalı not", true).Message.UUID),
	})
	f.must(err)
	f.send(404, sessions["ayse"], "", post, fileURL(r, note.UUID), nil, nil)

	// A colleague with the role all answers under her own name; the others do
	// not see the request at all.
	form(201, "selma", messages(r), fields{"content": "Bende de oluyor"}, nil, nil)
	if got := thread("ayse", r); got[0].Content != "Bende de oluyor" || got[0].SenderName == nil || *got[0].SenderName != "selma" {
		t.Fatalf("colleague = %+v", got[0])
	}
	for _, as := range []string{"mehmet", "zeynep"} {
		form(404, as, messages(r), fields{"content": "x"}, nil, nil)
	}

	// Writing opens what was resolved or closed again; a repeated send does not.
	key := uuid.NewString()
	for _, status := range []string{"resolved", "closed", "snoozed"} {
		f.exec("UPDATE conversations SET status = $2, resolved_at = CASE WHEN $2 <> 'snoozed' THEN now() END, closed_at = CASE WHEN $2 = 'closed' THEN now() END, snoozed_until = CASE WHEN $2 = 'snoozed' THEN now() + interval '1 day' END WHERE id = $1", conv.ID, status)
		if status == "snoozed" {
			key = uuid.NewString()
		}
		var out model.PortalRequest
		form(201, "ayse", messages(r), fields{"content": "Hâlâ açılmıyor", "key": key}, nil, &out)
		want := model.CategoryOpen
		if status == "closed" { // the same key as before
			want = model.CategoryResolved
		}
		if out.Status.Category != want {
			t.Errorf("%s: %s after writing, want %s", status, out.Status.Category, want)
		}
	}
	f.exec("UPDATE conversations SET status = 'closed', closed_at = now() WHERE id = $1", conv.ID)
	form(201, "ayse", messages(r), fields{"content": ""}, []file{{"a.txt", "bir"}, {"b.txt", "iki"}}, nil)
	conv, err = f.q.GetConversationByUUID(f.ctx, db.GetConversationByUUIDParams{OrganizationID: org, Uuid: r.UUID})
	f.must(err)
	if conv.Status != "open" || conv.ClosedAt.Valid || conv.ResolvedAt.Valid {
		t.Errorf("a closed conversation = %s, %v, %v", conv.Status, conv.ClosedAt, conv.ResolvedAt)
	}
	if got := thread("ayse", r); len(got) != 6 || len(got[0].Attachments) != 2 {
		t.Errorf("%d messages, the last with %d files", len(got), len(got[0].Attachments))
	}

	// What is refused leaves nothing behind.
	rows, files := f.count("SELECT count(*) FROM messages WHERE organization_id = $1", org), stored()
	for name, c := range map[string]struct {
		want  int
		path  string
		in    fields
		files []file
	}{
		"no subject":        {400, requests, fields{"content": "x"}, nil},
		"long subject":      {400, requests, fields{"subject": strings.Repeat("a", 501), "content": "x"}, nil},
		"no text":           {400, requests, fields{"subject": "x"}, []file{{"a.txt", "a"}}},
		"empty":             {400, messages(r), fields{"content": " "}, nil},
		"long text":         {400, messages(r), fields{"content": strings.Repeat("a", convusecase.MaxMessageLength+1)}, nil},
		"bad key":           {400, messages(r), fields{"content": "x", "key": "1"}, nil},
		"nil key":           {400, messages(r), fields{"content": "x", "key": uuid.Nil.String()}, nil},
		"a virus":           {422, messages(r), fields{"content": "x"}, []file{{"a.txt", "temiz"}, {"b.txt", "virus"}}},
		"scanner down":      {503, messages(r), fields{"content": "x"}, []file{{"a.txt", "down"}}},
		"a program":         {415, messages(r), fields{"content": "x"}, []file{{"a.exe", "MZ"}}},
		"a large file":      {413, messages(r), fields{"content": "x"}, []file{{"a.txt", strings.Repeat("a", 1<<10+1)}}},
		"six files":         {400, messages(r), fields{"content": "x"}, slices.Repeat([]file{{"a.txt", "a"}}, 6)},
		"unknown category":  {400, requests, fields{"subject": "x", "content": "x", "category_uuid": uuid.NewString()}, []file{{"a.txt", "a"}}},
		"a hidden project":  {404, base + "/projects/" + other.Uuid.String() + "/requests", fields{"subject": "x", "content": "x"}, nil},
		"a missing project": {404, base + "/projects/" + uuid.NewString() + "/requests", fields{"subject": "x", "content": "x"}, nil},
	} {
		body := form(c.want, "ayse", c.path, c.in, c.files, nil)
		if n := f.count("SELECT count(*) FROM messages WHERE organization_id = $1", org); n != rows || stored() != files {
			t.Errorf("%s left %d messages and %d files: %s", name, n-rows, stored()-files, body)
		}
	}
	// Leaving the project while the files are scanned counts too.
	f.scanner.hook = func() {
		f.exec("UPDATE work_project_customers SET accepted_at = NULL, account_id = NULL WHERE organization_id = $1 AND email = 'ayse@musteri.test'", org)
	}
	form(404, "ayse", messages(r), fields{"content": "x"}, []file{{"a.txt", "a"}}, nil)
	f.scanner.hook = nil
	if n := f.count("SELECT count(*) FROM messages WHERE organization_id = $1", org); n != rows || stored() != files {
		t.Errorf("after leaving: %d messages and %d files", n-rows, stored()-files)
	}

	// Two requests at once open one inbox (organization b has none yet).
	pb := f.project("b", "BBB", nil)
	cb := f.contact("b", "Bora", 0)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := f.inbox.ReceivePortal(f.ctx, convusecase.PortalMessage{OrganizationID: f.orgs["b"], ContactID: cb.ID, Subject: "x", Content: "x", Key: uuid.New()}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := f.count("SELECT count(*) FROM channel_instances WHERE organization_id = $1 AND channel_type = 'portal'", f.orgs["b"]); n != 1 {
		t.Errorf("%d portal inboxes in b", n)
	}
	form(404, "selma", base+"/projects/"+pb.Uuid.String()+"/requests", fields{"subject": "x", "content": "x"}, nil, nil)

	// The inbox cannot be connected or removed by hand, but paused: then the
	// portal takes no new requests.
	if types := chans.Types(); len(types) != 0 {
		t.Errorf("types to connect = %+v", types)
	}
	inbox, err := f.q.GetPortalChannelInstance(f.ctx, org)
	f.must(err)
	if _, err := chans.Delete(f.ctx, org, inbox.Uuid); err == nil {
		t.Error("the portal inbox was removed")
	}
	if n, err := f.q.CountChannelInstances(f.ctx, org); err != nil || n != 1 {
		t.Errorf("%d inboxes count for the plan: %v", n, err)
	}
	f.exec("UPDATE channel_instances SET status = 'paused' WHERE id = $1", inbox.ID)
	if body := form(409, "selma", requests, fields{"subject": "x", "content": "x"}, nil, nil); !strings.Contains(body, "PORTAL_PAUSED") {
		t.Error(body)
	}
	f.exec("UPDATE channel_instances SET status = 'active' WHERE id = $1", inbox.ID)

	// A reply to somebody whose account is gone fails visibly.
	f.exec("UPDATE work_portal_accounts SET status = 'disabled' WHERE organization_id = $1 AND contact_id = $2", org, contacts["mehmet"].ID)
	lost := say(mehmets.UUID, "Duyuyor musunuz?", false)
	if n := f.count("SELECT count(*) FROM messages WHERE uuid = $1 AND status = 'failed'", lost.Message.UUID); n != 1 {
		t.Error("a reply nobody can read was marked as sent")
	}

	// An archived project takes answers but no new requests.
	f.exec("UPDATE work_projects SET archived_at = now() WHERE id = $1", p.ID)
	var projects struct{ Items []model.PortalProject }
	f.send(200, sessions["selma"], "", get, base+"/projects", nil, &projects)
	if len(projects.Items) != 1 || !projects.Items[0].Archived {
		t.Errorf("projects = %+v", projects.Items)
	}
	form(409, "selma", requests, fields{"subject": "x", "content": "x"}, nil, nil)
	form(201, "selma", messages(r), fields{"content": "Teşekkürler"}, nil, nil)
}
