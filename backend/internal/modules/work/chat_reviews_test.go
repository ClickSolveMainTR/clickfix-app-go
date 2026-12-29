package work_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/chatfiles"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	attachmentsrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/repository"
	attachmentsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/storage"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const chatReason = "Gizli kalması gereken bir şikâyet"

// chats is the custom role fixture with the chat review routes. boss, sales
// and keeper are admins of organization a, sales alone is one of b. The team
// channel has messages; nobody of them is in the team.
type chats struct {
	*customRoles
	stepped, impersonated bool
	svc                   *usecase.ChatReviews
	thread                int64
	channel, group        string
	project, private      string
	projectID             int64
	// before and after are outside the range that ask uses.
	root, reply, gone, before, after, file string
}

// LoadPrincipal makes the session one of a support member when impersonated.
func (c *chats) LoadPrincipal(_ *http.Request, claims jwt.Claims) (authctx.Principal, error) {
	id := uuid.MustParse(claims.Subject)
	p := authctx.Principal{UserID: id}
	for _, u := range c.users {
		if u.Uuid == id {
			p.UserInternal = u.ID
		}
	}
	if c.impersonated {
		other := uuid.New()
		p.ImpersonatorUserID = &other
	}
	return p, nil
}

func newChats(t *testing.T) *chats {
	c := &chats{customRoles: newCustomRoles(t), stepped: true}
	ctx := context.Background()
	scopes := orgResolver{}
	for name, sc := range map[string]orgctx.Scope{"a": c.a, "b": c.b} {
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkAdmin}
		scopes[name+"/admin"] = sc
		sc.Permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantWorkChatReview}
		scopes[name+"/chat"] = sc
		sc.Support = true
		scopes[name+"/support"] = sc
	}
	for user, org := range map[string]int64{"boss": c.a.ID, "sales": c.a.ID, "keeper": c.a.ID, "temp": c.b.ID} {
		c.makeAdmin(user, org)
	}
	store := attachmentsusecase.New(attachmentsrepository.NewPostgres(c.pool, c.q), storage.NewMemory(), "work-test-secret", config.AttachmentConfig{MaxFileBytes: 1 << 10}, nil)
	c.svc = usecase.NewChatReviews(c.pool, c.q, store)
	stepUp := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !c.stepped {
				response.StepUpRequired(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{c.a.ID: true, c.b.ID: true}})
	work.RegisterChatReviewRoutes(c.mux, svc, handler.NewChatReviews(c.svc, c.rec), c.token, c, scopes, stepUp)

	thread := func(kind, title string) (int64, string) {
		var id int64
		var uid uuid.UUID
		c.must(c.pool.QueryRow(ctx, "INSERT INTO internal_threads (organization_id, kind, title, created_by) VALUES ($1, $2, $3, $4) RETURNING id, uuid", c.a.ID, kind, title, c.users["lead"].ID).Scan(&id, &uid))
		return id, uid.String()
	}
	c.thread, c.channel = thread("channel", "Ekip")
	c.exec("INSERT INTO work_channels (organization_id, thread_id, team_id) VALUES ($1, $2, $3)", c.a.ID, c.thread, c.team.ID)
	_, c.group = thread("group", "Grup")
	for _, p := range []struct {
		key, privacy string
		channel      *string
	}{{"RE", "restricted", &c.project}, {"PR", "private", &c.private}} {
		out := c.as("boss", 201, "POST", "projects", obj{"name": p.key, "key": p.key, "privacy": p.privacy, "owner_department_uuid": c.ops})
		row, err := c.q.GetWorkProjectByUUID(ctx, db.GetWorkProjectByUUIDParams{OrganizationID: c.a.ID, Uuid: uuid.MustParse(out["uuid"].(string))})
		c.must(err)
		id, uid := thread("channel", p.key)
		c.exec("INSERT INTO work_channels (organization_id, thread_id, project_id) VALUES ($1, $2, $3)", c.a.ID, id, row.ID)
		*p.channel = uid
		if p.key == "RE" {
			c.projectID = row.ID
		}
	}

	message := func(user, body string, hoursAgo int, parent string) string {
		var id uuid.UUID
		c.must(c.pool.QueryRow(ctx, `INSERT INTO internal_messages (organization_id, thread_id, sender_id, body, client_id, created_at, parent_id)
			VALUES ($1, $2, $3, $4, gen_random_uuid(), now() - make_interval(hours => $5::int), (SELECT id FROM internal_messages WHERE uuid = NULLIF($6::text, '')::uuid)) RETURNING uuid`,
			c.a.ID, c.thread, c.users[user].ID, body, hoursAgo, parent).Scan(&id))
		return id.String()
	}
	c.before = message("lead", "ÖNCE", 30, "")
	c.root = message("lead", "İlk mesaj", 20, "")
	c.reply = message("agent", "Eski mesaja yanıt", 18, c.before)
	c.gone = message("agent", "SİLİNEN", 16, "")
	c.exec("UPDATE internal_messages SET body = '', deleted_at = now() WHERE uuid = $1", c.gone)
	c.after = message("lead", "SONRA", 2, "")
	added, err := chatfiles.Add(ctx, c.q, store, c.a, c.users["lead"].ID, uuid.MustParse(c.root), "rapor.txt", "text/plain", strings.NewReader("içerik"))
	c.must(err)
	c.file = added.UUID.String()
	return c
}

func (c *chats) makeAdmin(user string, org int64) {
	c.Helper()
	c.exec(`UPDATE organization_members SET role_id = (SELECT id FROM roles WHERE slug = 'admin' AND scope = 'tenant' AND organization_id IS NULL)
		WHERE organization_id = $1 AND user_id = $2`, org, c.users[user].ID)
	c.exec(`INSERT INTO organization_member_roles (organization_id, member_id, role_id)
		SELECT organization_id, id, role_id FROM organization_members WHERE organization_id = $1 AND user_id = $2 ON CONFLICT DO NOTHING`, org, c.users[user].ID)
}

func (c *chats) exec(sql string, args ...any) {
	c.Helper()
	_, err := c.pool.Exec(context.Background(), sql, args...)
	c.must(err)
}

func (c *chats) list(sql string, args ...any) []string {
	c.Helper()
	rows, err := c.pool.Query(context.Background(), sql, args...)
	c.must(err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	c.must(err)
	return out
}

// body asks for the messages of 24 to 10 hours ago.
func (c *chats) body(channel string) obj {
	return obj{"channel_uuid": channel, "from": time.Now().Add(-24 * time.Hour), "to": time.Now().Add(-10 * time.Hour), "reason": chatReason}
}

func (c *chats) in(want int, user, method, path string, body any) obj {
	c.Helper()
	return c.call(want, user, "a/chat", method, strings.Replace(strings.TrimSuffix("chat-reviews/"+path, "/"), "/?", "?", 1), body)
}

func (c *chats) ask(channel string) string {
	c.Helper()
	return c.in(201, "boss", "POST", "", c.body(channel))["uuid"].(string)
}

func (c *chats) approved(channel string) string {
	c.Helper()
	id := c.ask(channel)
	c.in(200, "sales", "POST", id+"/approve", nil)
	return id
}

// audit lists the audit actions about a review, without the common prefix.
func (c *chats) audit(id string) []string {
	c.Helper()
	return c.list("SELECT replace(action, 'work.chat_reviews.', '') FROM work_audit_events WHERE organization_id = $1 AND resource_uuid = $2 ORDER BY seq", c.a.ID, id)
}

func (c *chats) code(want int, user, method, path string, code string) {
	c.Helper()
	if e := c.in(want, user, method, path, nil); e["code"] != code {
		c.Errorf("%s %s %s = %v, want %s", user, method, path, e["code"], code)
	}
}

// TestChatReviewFourEyes is the done condition of TMS-64: one person cannot
// open a review alone.
func TestChatReviewFourEyes(t *testing.T) {
	c := newChats(t)
	id := c.ask(c.channel)
	c.code(403, "boss", "POST", id+"/approve", "WORK_CHAT_REVIEW_FORBIDDEN")
	if e := c.in(403, "boss", "POST", id+"/reject", obj{"reason": "Hayır"}); e["code"] != "WORK_CHAT_REVIEW_FORBIDDEN" {
		t.Errorf("own rejection = %v", e)
	}
	c.code(409, "boss", "GET", id+"/messages", "WORK_CHAT_REVIEW_CLOSED")
	for status, extra := range map[string]string{"approved": ", expires_at = now() + interval '1 hour'", "rejected": ""} {
		_, err := c.pool.Exec(context.Background(), "UPDATE work_chat_reviews SET status = $2, decided_at = now(), decided_by = requested_by"+extra+" WHERE uuid = $1", id, status)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.ConstraintName != "chk_work_chat_reviews_four_eyes" {
			t.Errorf("own decision in the database (%s) = %v", status, err)
		}
	}

	// The second person needs a step-up.
	c.stepped = false
	c.code(403, "sales", "POST", id+"/approve", "STEP_UP_REQUIRED")
	c.stepped = true
	out := c.in(200, "sales", "POST", id+"/approve", nil)
	expires, _ := time.Parse(time.RFC3339, out["expires_at"].(string))
	decided, _ := time.Parse(time.RFC3339, out["decided_at"].(string))
	if out["open"] != true || expires.Sub(decided) != 24*time.Hour || out["decided_by"].(obj)["uuid"] != c.users["sales"].Uuid.String() {
		t.Errorf("approved = %v", out)
	}
	c.code(409, "keeper", "POST", id+"/approve", "WORK_CHAT_REVIEW_DECIDED")
	c.in(200, "boss", "GET", id+"/messages", nil)
	if got := c.audit(id); !slices.Equal(got, []string{"created", "approved", "read"}) {
		t.Errorf("audit = %v", got)
	}

	// Whoever asked must still be allowed to when it is approved.
	other := c.ask(c.project)
	c.exec("DELETE FROM organization_member_roles mr USING organization_members m WHERE mr.member_id = m.id AND m.organization_id = $1 AND m.user_id = $2", c.a.ID, c.users["boss"].ID)
	c.code(409, "sales", "POST", other+"/approve", "WORK_CHAT_REVIEW_CLOSED")

	// Without a second person nothing can be asked for. sales is alone now.
	c.exec("UPDATE users SET status = 'disabled' WHERE id = $1", c.users["keeper"].ID)
	if e := c.in(409, "sales", "POST", "", c.body(c.channel)); e["code"] != "WORK_CHAT_REVIEW_NO_APPROVER" {
		t.Errorf("alone = %v", e)
	}
}

// Of decisions at the same time one counts.
func TestChatReviewDecidedOnce(t *testing.T) {
	c := newChats(t)
	id := uuid.MustParse(c.ask(c.channel))
	errs := make([]error, 6)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			ctx, sales, keeper := context.Background(), c.users["sales"].ID, c.users["keeper"].ID
			if i%2 == 0 {
				_, errs[i] = c.svc.Approve(ctx, c.a.ID, sales, id)
			} else {
				_, errs[i] = c.svc.Reject(ctx, c.a.ID, keeper, id, model.ChatReviewRejection{Reason: "Hayır"})
			}
		})
	}
	wg.Wait()
	done := 0
	for _, err := range errs {
		if err == nil {
			done++
		} else if !errors.Is(err, model.ErrChatReviewDecided) {
			t.Errorf("concurrent decision = %v", err)
		}
	}
	if got := c.audit(id.String()); done != 1 || len(got) != 2 {
		t.Errorf("%d decisions, audit = %v", done, got)
	}
	// The use case wrote no activity; the check at the end compares the two logs.
	c.exec(`INSERT INTO activity_events (organization_id, actor_user_id, action, resource, resource_uuid, payload)
		SELECT organization_id, actor_id, action, resource, resource_uuid, payload FROM work_audit_events WHERE organization_id = $1 AND resource_uuid = $2 AND action <> 'work.chat_reviews.created'`, c.a.ID, id)
}

// TestChatReviewReads is the other half of the done condition: every read is
// on record, and one that is not on record does not happen.
func TestChatReviewReads(t *testing.T) {
	c := newChats(t)
	id := c.approved(c.channel)
	page := c.in(200, "boss", "GET", id+"/messages?limit=2", nil)
	items := page["items"].([]any)
	first, second := items[0].(obj), items[1].(obj)
	if page["total"] != 3.0 || len(items) != 2 || first["uuid"] != c.root || first["body"] != "İlk mesaj" || first["sender"].(obj)["name"] != "lead" {
		t.Fatalf("page = %v", page)
	}
	// The message it answers is outside the range.
	if second["uuid"] != c.reply || second["parent_uuid"] != c.before {
		t.Errorf("reply = %v", second)
	}
	files := first["files"].([]any)
	if len(files) != 1 || files[0].(obj)["uuid"] != c.file {
		t.Errorf("files = %v", files)
	}
	rest := c.in(200, "boss", "GET", id+"/messages?limit=2&offset=2", nil)["items"].([]any)
	if len(rest) != 1 || rest[0].(obj)["uuid"] != c.gone || rest[0].(obj)["body"] != "" || rest[0].(obj)["deleted_at"] == nil {
		t.Errorf("deleted message = %v", rest)
	}
	link := func(want int, user, message string) {
		c.Helper()
		c.in(want, user, "POST", id+"/messages/"+message+"/attachments/"+c.file+"/signed-url", nil)
	}
	link(200, "boss", c.root)
	link(404, "boss", c.reply)  // not its file
	link(404, "boss", c.before) // outside the range
	link(404, "sales", c.root)  // the one who approved

	if got := c.audit(id); !slices.Equal(got, []string{"created", "approved", "read", "read", "file_opened"}) {
		t.Errorf("audit = %v", got)
	}
	want := fmt.Sprintf("%s 2 0 2 %s %s", c.channel, c.root, c.reply)
	if got := c.list(`SELECT concat_ws(' ', payload->>'channel_uuid', payload->>'limit', payload->>'offset', payload->>'count', payload->>'first_message_uuid', payload->>'last_message_uuid')
		FROM work_audit_events WHERE organization_id = $1 AND action = 'work.chat_reviews.read' ORDER BY seq LIMIT 1`, c.a.ID); !slices.Equal(got, []string{want}) {
		t.Errorf("read = %v, want %s", got, want)
	}
	for _, table := range []string{"work_audit_events", "activity_events", "outbox_events"} {
		if got := c.list("SELECT payload::text FROM "+table+" WHERE organization_id = $1 AND (payload::text LIKE '%şikâyet%' OR payload::text LIKE '%mesaj%')", c.a.ID); len(got) != 0 {
			t.Errorf("%s has the reason or the text: %v", table, got)
		}
	}

	// The log cannot be written: nothing is read.
	name := "tms64_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	c.exec("CREATE FUNCTION " + name + "() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN RAISE EXCEPTION 'log is down'; END $f$")
	t.Cleanup(func() { _, _ = c.pool.Exec(context.Background(), "DROP FUNCTION IF EXISTS "+name+" CASCADE") })
	c.exec(fmt.Sprintf("CREATE TRIGGER %s BEFORE INSERT ON work_audit_events FOR EACH ROW WHEN (NEW.organization_id = %d) EXECUTE FUNCTION %s()", name, c.a.ID, name))
	if out := c.in(500, "boss", "GET", id+"/messages", nil); out["items"] != nil {
		t.Errorf("messages without a record: %v", out)
	}
	link(500, "boss", c.root)
	c.exec("DROP FUNCTION " + name + " CASCADE")
}

// Only the person who asked reads, in their own session, with the permission.
func TestChatReviewReaders(t *testing.T) {
	c := newChats(t)
	id := c.approved(c.channel)
	path := "chat-reviews/" + id + "/messages"
	c.code(404, "sales", "GET", id+"/messages", "NOT_FOUND")
	c.code(404, "keeper", "GET", id+"/messages", "NOT_FOUND")
	c.call(403, "boss", "a/member", "GET", path, nil) // the permission was taken away
	c.call(403, "boss", "a/admin", "GET", path, nil)  // tenant.work.admin is not enough
	c.call(403, "boss", "a/support", "GET", path, nil)
	c.call(404, "boss", "b/chat", "GET", path, nil)
	c.impersonated = true
	c.code(403, "boss", "GET", id+"/messages", "WORK_CHAT_REVIEW_FORBIDDEN")
	pending := c.body(c.project)
	c.in(403, "boss", "POST", "", pending)
	c.code(403, "keeper", "POST", id+"/approve", "WORK_CHAT_REVIEW_FORBIDDEN")
	c.impersonated = false
	if got := c.audit(id); !slices.Equal(got, []string{"created", "approved"}) {
		t.Errorf("a refused read is on record: %v", got)
	}

	// The other organization sees nothing of it.
	for _, p := range []struct{ method, path string }{{"GET", ""}, {"POST", "/approve"}, {"POST", "/cancel"}, {"POST", "/revoke"}} {
		c.call(404, "temp", "b/chat", p.method, "chat-reviews/"+id+p.path, nil)
	}
	if out := c.call(200, "temp", "b/chat", "GET", "chat-reviews?box=to_decide", nil); out["total"] != 0.0 {
		t.Errorf("foreign list = %v", out)
	}
	if out := c.call(200, "temp", "b/chat", "GET", "chat-reviews/channels", nil); out["total"] != 0.0 {
		t.Errorf("foreign channels = %v", out)
	}

	// Lists: one's own, and everybody else's.
	total := func(user, query string) any { return c.in(200, user, "GET", "?"+query, nil)["total"] }
	if a, b, d, e := total("boss", "box=mine"), total("boss", "box=to_decide"), total("sales", "box=to_decide&status=approved"), total("sales", "box=to_decide&status=pending"); a != 1.0 || b != 0.0 || d != 1.0 || e != 0.0 {
		t.Errorf("lists = %v %v %v %v", a, b, d, e)
	}
}

// The access has a beginning and an end.
func TestChatReviewWindow(t *testing.T) {
	c := newChats(t)
	closed := func(id string) {
		c.Helper()
		c.code(409, "boss", "GET", id+"/messages", "WORK_CHAT_REVIEW_CLOSED")
	}
	rejected := c.ask(c.channel)
	closed(rejected)
	if got := field(t, c.in(400, "sales", "POST", rejected+"/reject", obj{"reason": " "})); got != "reason too_short" && got != "reason required" {
		t.Errorf("empty reason = %s", got)
	}
	if out := c.in(200, "sales", "POST", rejected+"/reject", obj{"reason": "Gerek yok"}); out["decision_reason"] != "Gerek yok" || out["expires_at"] != nil {
		t.Errorf("rejected = %v", out)
	}
	closed(rejected)

	cancelled := c.ask(c.channel)
	c.code(403, "sales", "POST", cancelled+"/cancel", "WORK_CHAT_REVIEW_FORBIDDEN")
	c.in(200, "boss", "POST", cancelled+"/cancel", nil)
	closed(cancelled)
	c.code(409, "sales", "POST", cancelled+"/approve", "WORK_CHAT_REVIEW_DECIDED")
	c.code(409, "sales", "POST", cancelled+"/revoke", "WORK_CHAT_REVIEW_CLOSED")

	revoked := c.approved(c.channel)
	c.in(200, "boss", "GET", revoked+"/messages", nil)
	if out := c.in(200, "keeper", "POST", revoked+"/revoke", nil); out["open"] != false || out["revoked_at"] == nil {
		t.Errorf("revoked = %v", out)
	}
	closed(revoked)
	c.code(409, "keeper", "POST", revoked+"/revoke", "WORK_CHAT_REVIEW_CLOSED")

	expired := c.approved(c.channel)
	c.exec("UPDATE work_chat_reviews SET expires_at = now() - interval '1 second' WHERE uuid = $1", expired)
	closed(expired)
	c.code(409, "keeper", "POST", expired+"/revoke", "WORK_CHAT_REVIEW_CLOSED")
	if out := c.in(200, "boss", "GET", expired, nil); out["open"] != false || out["status"] != "approved" {
		t.Errorf("expired = %v", out)
	}
	if got := c.list("SELECT replace(event_name, 'work.chat_review.', '') FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.chat_review.%' ORDER BY id", c.a.ID); !slices.Equal(got,
		[]string{"created", "rejected", "created", "cancelled", "created", "approved", "revoked", "created", "approved"}) {
		t.Errorf("events = %v", got)
	}
}

// What can be asked for: work channels, not those of private projects.
func TestChatReviewRequest(t *testing.T) {
	c := newChats(t)
	out := c.in(200, "boss", "GET", "channels", nil)
	titles := []string{}
	for _, i := range out["items"].([]any) {
		titles = append(titles, i.(obj)["title"].(string)+" "+i.(obj)["scope"].(string))
	}
	if !slices.Equal(titles, []string{"Ekip team", "RE project"}) || out["total"] != 2.0 {
		t.Errorf("channels = %v", out)
	}
	if out := c.in(200, "boss", "GET", "channels?q=EK", nil); out["total"] != 1.0 {
		t.Errorf("search = %v", out)
	}
	for _, channel := range []string{c.group, c.private, uuid.NewString()} {
		c.in(404, "boss", "POST", "", c.body(channel))
	}
	now := time.Now()
	for want, change := range map[string]obj{
		"reason too_short":       {"reason": "kısa"},
		"reason too_long":        {"reason": strings.Repeat("ş", 501)},
		"duration_hours invalid": {"duration_hours": 73},
		"from required":          {"from": nil},
		"to required":            {"to": nil},
		"from invalid":           {"from": now.Add(time.Hour), "to": now.Add(2 * time.Hour)},
		"from too_long":          {"from": now.AddDate(0, 0, -92)},
	} {
		in := c.body(c.channel)
		for k, v := range change {
			in[k] = v
		}
		if got := field(t, c.in(400, "boss", "POST", "", in)); got != want {
			t.Errorf("%v = %s, want %s", change, got, want)
		}
	}
	// The end of a range in the future is now, so later messages stay out.
	in := c.body(c.channel)
	in["to"], in["duration_hours"] = now.Add(48*time.Hour), 72
	out = c.in(201, "boss", "POST", "", in)
	if to, _ := time.Parse(time.RFC3339, out["to"].(string)); to.After(time.Now().Add(time.Minute)) || out["duration_hours"] != 72.0 {
		t.Errorf("range = %v", out)
	}
	if e := c.in(409, "boss", "POST", "", c.body(c.channel)); e["code"] != "WORK_CHAT_REVIEW_PENDING" {
		t.Errorf("second = %v", e)
	}

	// The project becomes private: nothing to approve, read or name any more.
	private := func(p string) {
		c.exec("UPDATE work_projects SET privacy = $2 WHERE id = $1", c.projectID, p)
	}
	id := c.ask(c.project)
	private("private")
	c.code(409, "sales", "POST", id+"/approve", "WORK_CHAT_REVIEW_CLOSED")
	private("restricted")
	c.in(200, "sales", "POST", id+"/approve", nil)
	c.in(200, "boss", "GET", id+"/messages", nil)
	private("private")
	c.code(409, "boss", "GET", id+"/messages", "WORK_CHAT_REVIEW_CLOSED")
	if out := c.in(200, "sales", "GET", id, nil); out["channel"] != nil || out["open"] != false {
		t.Errorf("channel of a private project = %v", out)
	}
}
