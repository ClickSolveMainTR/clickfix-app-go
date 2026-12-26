package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestComments covers TMS-24 over HTTP: writing, mentions, the edit history,
// who may change what, isolation, events and audit.
func TestComments(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)
	suffix := uuid.NewString()[:8]
	// lead manages the project, eda edits it, ali and can only view it;
	// outsider is a member without a role and guest may not use the module.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "eda", "ali", "can", "outsider", "guest"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "comment-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Comment " + name + suffix, OwnerUserID: users["admin"].ID})
		if err != nil {
			t.Fatal(err)
		}
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "eda", "ali", "can", "outsider", "guest"} {
		if _, err := orgSvc.AddMember(ctx, orgUUIDs["a"], users[m].Uuid, "agent"); err != nil {
			t.Fatal(err)
		}
	}
	orgIDs := []int64{orgs["a"], orgs["b"]}
	t.Cleanup(func() {
		for _, stmt := range []string{"DELETE FROM outbox_events WHERE organization_id = ANY($1)", "DELETE FROM activity_events WHERE organization_id = ANY($1)", "DELETE FROM organizations WHERE id = ANY($1)"} {
			if _, err := pool.Exec(ctx, stmt, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	if _, err := pool.Exec(ctx, `DELETE FROM organization_member_roles USING organization_members m
		WHERE m.id = member_id AND m.organization_id = $1 AND m.user_id = $2`, orgs["a"], users["guest"].ID); err != nil {
		t.Fatal(err)
	}
	az, err := authz.New(pool, q, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	d, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	manages := authz.Tuple{Object: authz.Object{Type: authz.TypeDepartment, ID: d.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}
	if err := az.Write(ctx, q, orgs["a"], []authz.Tuple{manages}, nil); err != nil {
		t.Fatal(err)
	}
	projects := usecase.NewProjects(pool, q, az, az)
	tasks := usecase.NewTasks(projects)
	key, restricted := "MOB", "restricted"
	mob, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &restricted, OwnerDepartmentUUID: &d.Uuid})
	if err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]string{"eda": authz.Editor, "ali": authz.Viewer, "can": authz.Viewer} {
		if _, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, mob.UUID, users[name].Uuid, model.MemberInput{Role: role}); err != nil {
			t.Fatal(err)
		}
	}
	newTask := func(title string) model.TaskDetail {
		t.Helper()
		task, err := tasks.Create(ctx, orgs["a"], users["lead"].ID, mob.UUID, model.TaskInput{Title: &title})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	task, other := newTask("Giriş"), newTask("Çıkış")

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{orgs["a"]: true, orgs["b"]: true}})
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	work.RegisterTaskRoutes(mux, svc, handler.NewTasks(tasks, activity.NewRecorder(q, nil)), tokens, ids, resolver)

	type obj = map[string]any
	const get, post, patch, del = http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete
	call := func(as, org, method, path string, body any, want int, dst any) string {
		t.Helper()
		raw := []byte{}
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "/v1/work"+path, bytes.NewReader(raw))
		access, _, _ := tokens.IssueAccess(jwt.AccessInput{UserID: users[as].Uuid})
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set(orgctx.HeaderName, org)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s %s %s in %s = %d, want %d: %s", as, method, path, org, rr.Code, want, rr.Body)
		}
		if dst != nil {
			if err := json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}); err != nil {
				t.Fatal(err)
			}
		}
		return rr.Body.String()
	}
	people := func(names ...string) []uuid.UUID {
		out := []uuid.UUID{}
		for _, n := range names {
			out = append(out, users[n].Uuid)
		}
		return out
	}
	names := func(c model.Comment) (out []string) {
		for _, m := range c.Mentions {
			out = append(out, m.Name)
		}
		return out
	}
	// told are the people in the last event of the organization.
	told := func(name string) []int64 {
		t.Helper()
		var raw []byte
		if err := pool.QueryRow(ctx, "SELECT payload FROM outbox_events WHERE organization_id = $1 AND event_name = $2 ORDER BY id DESC LIMIT 1", orgs["a"], name).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "ekran") {
			t.Fatalf("the event carries the text: %s", raw)
		}
		var ev struct {
			Data struct {
				MentionedUserIDs []int64   `json:"mentioned_user_ids"`
				TaskUUID         uuid.UUID `json:"task_uuid"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Data.TaskUUID != task.UUID {
			t.Fatalf("task of the event = %s", raw)
		}
		return ev.Data.MentionedUserIDs
	}
	list := "/tasks/" + task.UUID.String() + "/comments"
	path := func(c model.Comment) string { return list + "/" + c.UUID.String() }

	// TMS-36: the description mentions people as well, and only new ones are told.
	toldBy := func(name string, id uuid.UUID) []int64 {
		t.Helper()
		var raw []byte
		if err := pool.QueryRow(ctx, "SELECT payload FROM outbox_events WHERE organization_id = $1 AND event_name = $2 AND payload::text LIKE '%' || $3 || '%' ORDER BY id DESC LIMIT 1", orgs["a"], name, id.String()).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var ev struct {
			Data struct {
				MentionedUserIDs []int64 `json:"mentioned_user_ids"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatal(err)
		}
		return ev.Data.MentionedUserIDs
	}
	mentioned := func(d model.TaskDetail) (out []string) {
		for _, m := range d.Mentions {
			out = append(out, m.Name)
		}
		return out
	}
	var d1 model.TaskDetail
	create := "/projects/" + mob.UUID.String() + "/tasks"
	call("eda", "a", post, create, obj{"title": "x", "mention_uuids": people("outsider")}, 400, nil)
	call("eda", "a", post, create, obj{"title": "Metin", "description": "@ali T bak", "mention_uuids": people("ali")}, 201, &d1)
	if got := toldBy("work.task.created", d1.UUID); !slices.Equal(mentioned(d1), []string{"ali"}) || !slices.Equal(got, []int64{users["ali"].ID}) {
		t.Fatalf("created = %v, told %v", mentioned(d1), got)
	}
	one := "/tasks/" + d1.UUID.String()
	call("eda", "a", patch, one, obj{"version": d1.Version, "description": "@ali T @can T", "mention_uuids": people("ali", "can")}, 200, &d1)
	if got := toldBy("work.task.updated", d1.UUID); !slices.Equal(mentioned(d1), []string{"ali", "can"}) || !slices.Equal(got, []int64{users["can"].ID}) {
		t.Fatalf("updated = %v, told %v", mentioned(d1), got)
	}
	call("eda", "a", patch, one, obj{"version": d1.Version, "mention_uuids": people("can", "ali")}, 200, &d1) // no change
	if d1.Version != 2 {
		t.Fatalf("version = %d", d1.Version)
	}
	call("eda", "a", patch, one, obj{"version": d1.Version, "description": "yeni"}, 200, &d1)
	if got := toldBy("work.task.updated", d1.UUID); len(d1.Mentions) != 2 || len(got) != 0 {
		t.Fatalf("mentions left out must stay: %v, told %v", mentioned(d1), got)
	}
	call("eda", "a", patch, one, obj{"version": d1.Version, "mention_uuids": people("outsider")}, 400, nil)
	call("ali", "a", patch, one, obj{"version": d1.Version, "mention_uuids": people()}, 403, nil)
	call("eda", "a", patch, one, obj{"version": d1.Version, "mention_uuids": people()}, 200, &d1)
	if len(d1.Mentions) != 0 {
		t.Fatalf("mentions = %v", mentioned(d1))
	}

	// Codes in a text turn into tasks, but only into those the caller sees.
	refs := func(as, org, codes string) (out []string) {
		t.Helper()
		var data struct{ Items []model.TaskRef }
		raw := call(as, org, get, "/task-refs?codes="+codes, nil, 200, &data)
		if data.Items == nil {
			t.Fatalf("items must be a list: %s", raw)
		}
		for _, r := range data.Items {
			out = append(out, r.Code+" "+r.Title)
		}
		return out
	}
	if got := refs("ali", "a", "mob-2,MOB-1,MOB-1,MOB-99,NONE-1"); !slices.Equal(got, []string{"MOB-1 Giriş", "MOB-2 Çıkış"}) {
		t.Fatalf("refs = %v", got)
	}
	if got := append(refs("outsider", "a", "MOB-1"), refs("admin", "b", "MOB-1")...); len(got) != 0 {
		t.Fatalf("refs of somebody else = %v", got)
	}
	for _, bad := range []string{"", "MOB", "MOB-0", "MOB-1x", strings.Repeat("MOB-1,", 51)} {
		call("ali", "a", get, "/task-refs?codes="+bad, nil, 400, nil)
	}
	call("eda", "a", del, one, nil, 200, nil)
	if got := refs("eda", "a", d1.Code); len(got) != 0 {
		t.Fatalf("a deleted task = %v", got)
	}

	// Whoever sees the task comments on it, a viewer too.
	var c model.Comment
	call("ali", "a", post, list, obj{"body": "  @eda T bu ekran bozuk ", "mention_uuids": people("eda", "eda")}, 201, &c)
	if c.Body != "@eda T bu ekran bozuk" || c.Author == nil || c.Author.Name != "ali" || !slices.Equal(names(c), []string{"eda"}) || c.EditedAt != nil || !c.CanEdit || !c.CanDelete {
		t.Fatalf("comment = %+v", c)
	}
	if got := told(commentEvent("created")); !slices.Equal(got, []int64{users["eda"].ID}) {
		t.Fatalf("told = %v", got)
	}

	// What a comment may not be, and who cannot be mentioned.
	for _, bad := range []obj{
		{}, {"body": "  "}, {"body": strings.Repeat("ş", 10001)}, {"body": "x", "mention_uuids": people("outsider")},
		{"body": "x", "mention_uuids": []uuid.UUID{uuid.New()}}, {"body": "x", "mention_uuids": make([]uuid.UUID, 51)},
	} {
		call("ali", "a", post, list, bad, 400, nil)
	}

	// An edit keeps the earlier text and tells only the new person.
	call("ali", "a", patch, path(c), obj{"body": c.Body, "mention_uuids": people("eda")}, 200, &c) // no change
	if c.EditedAt != nil {
		t.Fatal("nothing was edited")
	}
	call("ali", "a", patch, path(c), obj{"body": "İkinci ekran", "mention_uuids": people("eda", "can")}, 200, &c)
	if c.Body != "İkinci ekran" || c.EditedAt == nil || !slices.Equal(names(c), []string{"can", "eda"}) {
		t.Fatalf("edited = %+v", c)
	}
	if got := told(commentEvent("updated")); !slices.Equal(got, []int64{users["can"].ID}) {
		t.Fatalf("told = %v", got)
	}
	call("ali", "a", patch, path(c), obj{"body": "Üçüncü ekran"}, 200, &c)
	if len(c.Mentions) != 2 || len(told(commentEvent("updated"))) != 0 {
		t.Fatalf("mentions left out must stay: %+v", c)
	}
	var history struct{ Items []model.CommentEdit }
	call("can", "a", get, path(c)+"/edits", nil, 200, &history)
	if len(history.Items) != 2 || history.Items[0].PreviousBody != "@eda T bu ekran bozuk" || history.Items[1].PreviousBody != "İkinci ekran" {
		t.Fatalf("history = %+v", history)
	}
	// Who lost access since does not stand in the way of an edit.
	if err := projects.RemoveMember(ctx, orgs["a"], users["lead"].ID, mob.UUID, users["can"].Uuid); err != nil {
		t.Fatal(err)
	}
	call("ali", "a", patch, path(c), obj{"mention_uuids": people("can")}, 200, &c)
	if !slices.Equal(names(c), []string{"can"}) {
		t.Fatalf("mentions = %v", names(c))
	}
	call("ali", "a", patch, path(c), obj{"mention_uuids": people()}, 200, &c)
	if len(c.Mentions) != 0 {
		t.Fatalf("mentions = %v", names(c))
	}
	call("ali", "a", patch, path(c), obj{"mention_uuids": people("can")}, 400, nil)

	// Only the author edits; the author and a manager delete.
	call("eda", "a", patch, path(c), obj{"body": "x"}, 403, nil)
	call("lead", "a", patch, path(c), obj{"body": "x"}, 403, nil)
	call("eda", "a", del, path(c), nil, 403, nil)
	var second model.Comment
	call("eda", "a", post, list, obj{"body": "Baktım"}, 201, &second)
	var page struct {
		Items []model.Comment
		Total int64
	}
	call("lead", "a", get, list+"?limit=1", nil, 200, &page)
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].UUID != second.UUID || page.Items[0].CanEdit || !page.Items[0].CanDelete {
		t.Fatalf("page = %+v", page)
	}

	// Nobody else gets near them, not through another task either.
	for _, x := range [][2]string{{"outsider", "a"}, {"admin", "b"}} {
		call(x[0], x[1], get, list, nil, 404, nil)
		call(x[0], x[1], post, list, obj{"body": "x"}, 404, nil)
		call(x[0], x[1], patch, path(c), obj{"body": "x"}, 404, nil)
		call(x[0], x[1], del, path(c), nil, 404, nil)
		call(x[0], x[1], get, path(c)+"/edits", nil, 404, nil)
	}
	wrong := "/tasks/" + other.UUID.String() + "/comments/" + c.UUID.String()
	call("ali", "a", patch, wrong, obj{"body": "x"}, 404, nil)
	call("lead", "a", del, wrong, nil, 404, nil)
	call("ali", "a", get, wrong+"/edits", nil, 404, nil)

	facts := usecase.TaskFacts{Queries: q, Checker: az}
	if text, ok, err := facts.Comment(ctx, orgs["a"], c.UUID); err != nil || !ok || text != "Üçüncü ekran" {
		t.Fatalf("facts = %q %v %v", text, ok, err)
	}
	if _, ok, _ := facts.Comment(ctx, orgs["b"], c.UUID); ok {
		t.Fatal("a comment of another organization")
	}

	// Everybody in the organization sees an internal project, but only those
	// who may use the module can be mentioned.
	internal := "internal"
	if _, err := projects.Update(ctx, orgs["a"], users["lead"].ID, mob.UUID, model.ProjectInput{Privacy: &internal}); err != nil {
		t.Fatal(err)
	}
	call("eda", "a", post, list, obj{"body": "x", "mention_uuids": people("guest")}, 400, nil)
	var third model.Comment
	call("outsider", "a", post, list, obj{"body": "x", "mention_uuids": people("outsider")}, 201, &third)
	if ok, err := facts.CanView(ctx, orgs["a"], users["guest"].ID, task.UUID); err != nil || ok {
		t.Fatalf("guest can view = %v, %v", ok, err)
	}

	// Deleting takes the history along.
	call("lead", "a", del, path(c), nil, 200, nil)
	call("ali", "a", del, path(c), nil, 404, nil)
	call("outsider", "a", del, path(third), nil, 200, nil)
	count := func(sql string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, orgs["a"]).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count("SELECT (SELECT count(*) FROM work_comment_edits WHERE organization_id = $1) + (SELECT count(*) FROM work_comment_mentions WHERE organization_id = $1)"); n != 0 {
		t.Fatalf("%d rows left behind", n)
	}
	if task, err := tasks.Get(ctx, orgs["a"], users["lead"].ID, task.UUID); err != nil || task.Version != 1 {
		t.Fatalf("a comment must not change the task: %+v %v", task.Version, err)
	}

	// 3 written, 4 edits, 2 deleted: one event and one entry in each log.
	for sql, want := range map[string]int{
		"SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.comment.%'":       9,
		"SELECT count(*) FROM activity_events WHERE organization_id = $1 AND action LIKE 'work.tasks.comment_%'":   9,
		"SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action LIKE 'work.tasks.comment_%'": 9,
		"SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND payload::text LIKE '%ekran%'":       0,
	} {
		if n := count(sql); n != want {
			t.Fatalf("%s = %d, want %d", sql, n, want)
		}
	}

	// An archived project is read-only.
	if _, _, err := projects.SetArchived(ctx, orgs["a"], users["lead"].ID, mob.UUID, true); err != nil {
		t.Fatal(err)
	}
	call("eda", "a", post, list, obj{"body": "x"}, 409, nil)
	call("eda", "a", patch, path(second), obj{"body": "x"}, 409, nil)
	call("eda", "a", del, path(second), nil, 409, nil)
	call("eda", "a", get, list, nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].CanEdit || page.Items[0].CanDelete {
		t.Fatalf("archived = %+v", page.Items)
	}
}

func commentEvent(verb string) string { return "work.comment." + verb }
