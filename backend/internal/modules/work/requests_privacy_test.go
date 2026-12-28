package work_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
)

// TestCustomerPrivacy is the promise of the portal (TMS-46): a customer never
// gets internal notes, the team, tasks or the requests of another company, and
// cannot tell what they may not see from what does not exist.
func TestCustomerPrivacy(t *testing.T) {
	f := newRequestFixture(t)
	org, get, post := f.orgs["a"], http.MethodGet, http.MethodPost
	company := func(name string) (id int64) {
		t.Helper()
		f.must(f.pool.QueryRow(f.ctx, "INSERT INTO companies (organization_id, name) VALUES ($1, $2) RETURNING id", org, name).Scan(&id))
		return id
	}
	acme, rakip := company("Acme"), company("Rakip Firma")
	one := f.project("a", "ONE", map[string]string{"owner": authz.Manager})
	two := f.project("a", "TWO", map[string]string{"owner": authz.Manager})
	contacts := map[string]db.Contact{
		"ayse": f.contact("a", "Ayşe Acme", acme), "mert": f.contact("a", "Mert Acme", acme), "zeynep": f.contact("a", "Zeynep Rakip", rakip),
		"can": f.contact("a", "Can Şirketsiz", 0), "deniz": f.contact("a", "Deniz Şirketsiz", 0), "bekleyen": f.contact("a", "Bekleyen", acme),
	}
	// Ayşe has the default role; the others see all requests, by the project
	// (Mert, Can) or by their account (Zeynep). Bekleyen has not accepted yet.
	for name, role := range map[string][2]string{"ayse": {"own", "own"}, "mert": {"own", "all"}, "zeynep": {"all", "own"}, "can": {"all", "all"}, "bekleyen": {"all", "all"}} {
		var account int64
		f.must(f.pool.QueryRow(f.ctx, "INSERT INTO work_portal_accounts (organization_id, contact_id, email, role) VALUES ($1, $2, $3, $4) RETURNING id",
			org, contacts[name].ID, name+"@musteri.test", role[0]).Scan(&account))
		f.exec(`INSERT INTO work_project_customers (organization_id, project_id, email, role, token_hash, expires_at, account_id, accepted_at)
			VALUES ($1, $2, $3, $4, $5, now() + interval '1 day', CASE WHEN $7 THEN $6::bigint END, CASE WHEN $7 THEN now() END)`,
			org, one.ID, name+"@musteri.test", role[1], uuid.NewString(), account, name != "bekleyen")
	}

	link := func(p db.WorkProject, c db.Conversation) db.Conversation {
		t.Helper()
		f.send(200, f.user("owner"), "a", http.MethodPut, "/v1/work/requests/"+c.Uuid.String(), map[string]any{"project_uuid": p.Uuid}, nil)
		return c
	}
	convs := map[string]db.Conversation{}
	for name, c := range contacts {
		convs[name] = link(one, f.conversation("a", c, "Talep "+name, "owner"))
	}
	convs["unlinked"] = f.conversation("a", contacts["ayse"], "Projesiz konuşma", "")
	convs["elsewhere"] = link(two, f.conversation("a", contacts["ayse"], "Başka projede", ""))

	// What only the team knows, all of it around Ayşe's request.
	ayse := convs["ayse"]
	message := func(c db.Conversation, direction, sender string, contact *int64, kind, content, status string, private bool) (id uuid.UUID) {
		t.Helper()
		var agent *int64
		if sender == "agent" {
			agent = new(f.users["owner"].ID)
		}
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO messages (organization_id, conversation_id, direction, sender_type, sender_user_id, sender_contact_id, kind, content, status, private)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING uuid`, org, c.ID, direction, sender, agent, contact, kind, content, status, private).Scan(&id))
		return id
	}
	id := contacts["ayse"].ID
	message(ayse, "in", "contact", &id, "text", "Merhaba, giremiyorum", "received", false)
	message(ayse, "internal", "agent", nil, "note", "GİZLİ not", "recorded", true)
	message(ayse, "internal", "agent", nil, "text", "GİZLİ işaretli", "recorded", true)
	message(ayse, "internal", "system", nil, "event", "GİZLİ olay", "recorded", false)
	message(ayse, "out", "agent", nil, "text", "GİZLİ kuyrukta", "queued", false)
	message(ayse, "out", "agent", nil, "text", "GİZLİ gitmedi", "failed", false)
	deleted := message(ayse, "out", "agent", nil, "text", "GİZLİ silindi", "sent", false)
	f.exec("UPDATE messages SET deleted_at = now() WHERE uuid = $1", deleted)
	message(ayse, "out", "agent", nil, "text", "Bakıyoruz", "sent", false)
	f.exec("UPDATE conversations SET last_message_preview = 'GİZLİ önizleme', department_id = (SELECT owner_department_id FROM work_projects WHERE id = $2) WHERE id = $1", ayse.ID, one.ID)
	f.exec(`INSERT INTO work_tasks (organization_id, project_id, number, title, status_id, priority_id)
		SELECT $1, $2, 1, 'GİZLİ görev', (SELECT id FROM work_config_items WHERE organization_id = $1 AND kind = 'status' ORDER BY sort_order LIMIT 1),
			(SELECT id FROM work_config_items WHERE organization_id = $1 AND kind = 'priority' AND is_default)`, org, one.ID)
	secrets := []string{"GİZLİ", "Selin", "@example.test", "Dep ONE", "Rakip", "Mert", "Şirketsiz", "Projesiz", "Başka projede", "Proje TWO",
		f.users["owner"].Uuid.String(), convs["mert"].Uuid.String(), convs["zeynep"].Uuid.String()}

	base := "/v1/work/portal/" + f.slugs["a"]
	login := func(name string) string {
		t.Helper()
		in := map[string]string{"email": name + "@musteri.test"}
		f.send(202, "", "", post, base+"/auth/code", in, nil)
		in["code"] = f.mail.code()
		var s model.PortalSession
		f.send(200, "", "", post, base+"/auth/verify", in, &s)
		return "Portal " + s.Token
	}
	sessions := map[string]string{}
	for _, name := range []string{"ayse", "mert", "zeynep", "can", "bekleyen"} {
		sessions[name] = login(name)
	}
	at := func(p db.WorkProject) string { return base + "/projects/" + p.Uuid.String() + "/requests" }
	request := func(name string) string { return base + "/requests/" + convs[name].Uuid.String() }

	// Everything the portal says about Ayşe's request, and nothing more.
	fields := map[string][]string{
		base + "/projects":            {"archived", "name", "role", "uuid"},
		at(one):                       {"category", "contact_name", "created_at", "number", "own", "project", "status", "subject", "uuid"},
		request("ayse"):               {"category", "contact_name", "created_at", "number", "own", "project", "status", "subject", "uuid"},
		request("ayse") + "/messages": {"attachments", "content", "created_at", "edited_at", "sender", "sender_name", "uuid"},
	}
	for path, want := range fields {
		var data map[string]any
		body := f.send(200, sessions["ayse"], "", get, path, nil, &data)
		for _, secret := range secrets {
			if strings.Contains(body, secret) {
				t.Errorf("%s tells %q: %s", path, secret, body)
			}
		}
		rows := []any{data}
		if items, ok := data["items"].([]any); ok {
			rows = items
		}
		if len(rows) == 0 {
			t.Errorf("%s is empty", path)
		}
		for _, row := range rows {
			keys := []string{}
			for k := range row.(map[string]any) {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			if !slices.Equal(keys, want) {
				t.Errorf("%s has the fields %v, want %v", path, keys, want)
			}
		}
	}
	thread := func(as, name string) (out []string) {
		t.Helper()
		var page model.PortalMessages
		f.send(200, sessions[as], "", get, request(name)+"/messages", nil, &page)
		for _, m := range page.Items {
			who := m.Sender
			if m.SenderName != nil {
				who = *m.SenderName
			}
			out = append(out, who+": "+m.Content)
		}
		return out
	}
	if got := thread("ayse", "ayse"); !slices.Equal(got, []string{"support: Bakıyoruz", "Ayşe Acme: Merhaba, giremiyorum"}) {
		t.Errorf("messages = %v", got)
	}

	// Each customer sees their own requests or those of their company. Without
	// a company there is no "all": two people without one have nothing in common.
	missing := map[string]string{}
	answer := func(as, path string) string {
		t.Helper()
		var e struct {
			Error struct{ Code, Message string }
		}
		f.must(json.Unmarshal([]byte(f.send(404, sessions[as], "", get, path, nil, nil)), &e))
		if e.Error.Code == "" {
			t.Fatalf("%s: no error", path)
		}
		return e.Error.Code + " " + e.Error.Message
	}
	sees := map[string][]string{"ayse": {"ayse"}, "mert": {"ayse", "bekleyen", "mert"}, "zeynep": {"zeynep"}, "can": {"can"}, "bekleyen": {}}
	for as, want := range sees {
		missing["request"], missing["messages"] = answer(as, base+"/requests/"+uuid.NewString()), answer(as, base+"/requests/"+uuid.NewString()+"/messages")
		missing["project"] = answer(as, base+"/projects/"+uuid.NewString()+"/requests")
		if as == "bekleyen" {
			if got := answer(as, at(one)); got != missing["project"] {
				t.Errorf("an invitation that is not accepted = %q", got)
			}
		} else {
			var page struct {
				Items []model.PortalRequest
				Total int
			}
			f.send(200, sessions[as], "", get, at(one), nil, &page)
			got := []string{}
			for _, r := range page.Items {
				got = append(got, strings.TrimPrefix(r.Subject, "Talep "))
				if r.Own != (r.Subject == "Talep "+as) {
					t.Errorf("%s: own of %s = %v", as, r.Subject, r.Own)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, want) || page.Total != len(want) {
				t.Errorf("%s sees %v (%d), want %v", as, got, page.Total, want)
			}
		}
		if got := answer(as, at(two)); got != missing["project"] {
			t.Errorf("%s: a hidden project = %q, a missing one = %q", as, got, missing["project"])
		}
		for name := range convs {
			if slices.Contains(want, name) {
				f.send(200, sessions[as], "", get, request(name), nil, nil)
				f.send(200, sessions[as], "", get, request(name)+"/messages", nil, nil)
				continue
			}
			if got := answer(as, request(name)); got != missing["request"] {
				t.Errorf("%s: %s = %q, a missing one = %q", as, name, got, missing["request"])
			}
			if got := answer(as, request(name)+"/messages"); got != missing["messages"] {
				t.Errorf("%s: messages of %s = %q, of a missing one = %q", as, name, got, missing["messages"])
			}
		}
	}

	// Somebody else's conversation merged into hers stays theirs, with the
	// replies that may have answered them.
	other := contacts["zeynep"].ID
	message(convs["zeynep"], "in", "contact", &other, "text", "GİZLİ rakip mesajı", "received", false)
	message(convs["zeynep"], "out", "agent", nil, "text", "GİZLİ rakibe yanıt", "sent", false)
	_, err := f.inbox.Merge(f.ctx, org, convusecase.Actor{ID: f.users["owner"].ID}, ayse.Uuid, convs["zeynep"].Uuid)
	f.must(err)
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO messages (organization_id, conversation_id, direction, sender_type, content, status, created_at)
		VALUES ($1, $2, 'out', 'agent', 'Düzelttik', 'sent', now() + interval '1 second') RETURNING uuid`, org, ayse.ID).Scan(&deleted))
	if got := thread("ayse", "ayse"); !slices.Equal(got, []string{"support: Düzelttik", "Ayşe Acme: Merhaba, giremiyorum"}) {
		t.Errorf("messages after a merge = %v", got)
	}
	if got := answer("zeynep", request("zeynep")); got != missing["request"] {
		t.Errorf("a merged request = %q", got)
	}

	// The portal and the panel share no session, nor do two organizations.
	f.send(401, "", "", get, base+"/projects", nil, nil)
	f.send(401, f.user("owner"), "", get, request("ayse"), nil, nil)
	f.send(401, sessions["ayse"], "a", get, "/v1/work/requests/"+ayse.Uuid.String(), nil, nil)
	f.send(401, sessions["ayse"], "", get, "/v1/work/portal/"+f.slugs["b"]+"/projects", nil, nil)

	// Access ends with the customer's place in the project, at once.
	f.exec("DELETE FROM work_project_customers WHERE organization_id = $1 AND email = 'ayse@musteri.test'", org)
	if got := answer("ayse", request("ayse")); got != missing["request"] {
		t.Errorf("after leaving = %q", got)
	}
	f.exec("UPDATE contacts SET blocked = TRUE WHERE id = $1", contacts["mert"].ID)
	f.send(401, sessions["mert"], "", get, request("mert"), nil, nil)
}
