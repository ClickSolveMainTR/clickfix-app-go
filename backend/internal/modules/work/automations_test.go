package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	notifmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/model"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type sentNotifications struct{ to []int64 }

func (s *sentNotifications) Enqueue(_ context.Context, in notifmodel.EnqueueInput) ([]notifmodel.Notification, error) {
	s.to = append(s.to, *in.UserID)
	return nil, nil
}

// TestAutomations covers TMS-28: who may set rules, what they check, running
// them on the events of the outbox, loops, the rights of the owner, runs,
// isolation, events and audit.
func TestAutomations(t *testing.T) {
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	q := db.New(pool)
	suffix := uuid.NewString()[:8]
	// lead manages the department, pm only the project MOB, eda edits it, ali
	// sees it; outsider has no role. admin has tenant.work.admin.
	users, ids, userIDs := map[string]db.User{}, userLoader{}, []int64{}
	for _, name := range []string{"admin", "lead", "pm", "eda", "ali", "outsider"} {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "auto-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		must(err)
		users[name], ids[u.Uuid], userIDs = u, u.ID, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgUUIDs := map[string]int64{}, map[string]uuid.UUID{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Auto " + name + suffix, OwnerUserID: users["admin"].ID})
		must(err)
		orgs[name], orgUUIDs[name] = o.ID, o.UUID
	}
	for _, m := range []string{"lead", "pm", "eda", "ali", "outsider"} {
		_, err := orgSvc.AddMember(ctx, orgUUIDs["a"], users[m].Uuid, "agent")
		must(err)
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
	az, err := authz.New(pool, q, nil, "test")
	must(err)
	dept, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: orgs["a"], Name: "Yazılım", AiEnabled: true})
	must(err)
	must(az.Write(ctx, q, orgs["a"], []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: dept.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}}, nil))
	projects := usecase.NewProjects(pool, q, az, az)
	tasks := usecase.NewTasks(projects)
	config := usecase.NewConfig(projects)
	newProject := func(key, privacy string) model.ProjectDetail {
		t.Helper()
		p, err := projects.Create(ctx, orgs["a"], users["lead"].ID, model.ProjectInput{Key: &key, Name: &key, Privacy: &privacy, OwnerDepartmentUUID: &dept.Uuid})
		must(err)
		return p
	}
	mob, web := newProject("MOB", "restricted"), newProject("WEB", "restricted")
	for name, role := range map[string]string{"pm": authz.Manager, "eda": authz.Editor, "ali": authz.Viewer} {
		_, _, err := projects.SetMember(ctx, orgs["a"], users["lead"].ID, mob.UUID, users[name].Uuid, model.MemberInput{Role: role})
		must(err)
	}
	labels := []model.ConfigItemInput{{Name: "Acil", Color: "#ef4444"}, {Name: "Hata", Color: "#3b82f6"}, {Name: "Bak", Color: "#3b82f6"}}
	scope := orgctx.Scope{ID: orgs["a"], UUID: orgUUIDs["a"]}
	_, _, err = config.SetScope(ctx, scope, users["lead"].ID, authz.TypeDepartment, dept.Uuid, model.ConfigLabel, model.ConfigSetInput{Items: labels})
	must(err)
	// WEB has its own copy: same names, other items.
	_, _, err = config.SetProject(ctx, orgs["a"], users["lead"].ID, web.UUID, model.ConfigLabel, model.ConfigSetInput{Items: labels[:2]})
	must(err)

	tokens, err := jwt.NewManager("test-access-secret-0123456789abcdef", time.Minute, time.Hour)
	must(err)
	enabled := map[int64]bool{orgs["a"]: true, orgs["b"]: true}
	module := usecase.New(stubEntitlements{enabled: enabled})
	rules := usecase.NewAutomations(tasks)
	sent := &sentNotifications{}
	runner := usecase.NewAutomationRunner(rules, module, sent)
	mux := http.NewServeMux()
	resolver := configResolver{projectResolver{orgs: orgs, admin: users["admin"].ID}, orgUUIDs}
	work.RegisterAutomationRoutes(mux, module, handler.NewAutomations(rules, activity.NewRecorder(q, nil)), tokens, ids, resolver)

	type obj = map[string]any
	const get, post, put, patch, del = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete
	call := func(as, org, method, path string, body any, want int, dst any) {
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
			must(json.Unmarshal(rr.Body.Bytes(), &struct{ Data any }{dst}))
		}
	}
	mobRules := "/scopes/project/" + mob.UUID.String() + "/automations"
	deptRules := "/scopes/department/" + dept.Uuid.String() + "/automations"
	all := obj{"all": []any{}}
	when := func(field, op string, value any) obj { return obj{"field": field, "operator": op, "value": value} }
	rule := func(name, trigger string, conditions obj, actions ...any) obj {
		return obj{"name": name, "trigger": trigger, "conditions": conditions, "actions": actions, "enabled": true}
	}
	add := func(as, path string, body obj) (a model.Automation) {
		t.Helper()
		call(as, "a", post, path, body, 201, &a)
		return a
	}

	task := func(p model.ProjectDetail, title string) uuid.UUID {
		t.Helper()
		d, err := tasks.Create(ctx, orgs["a"], users["lead"].ID, p.UUID, model.TaskInput{Title: &title})
		must(err)
		return d.UUID
	}
	see := func(id uuid.UUID) model.TaskDetail {
		t.Helper()
		d, err := tasks.Get(ctx, orgs["a"], users["lead"].ID, id)
		must(err)
		return d
	}
	hasLabel := func(id uuid.UUID, name string) bool {
		return slices.ContainsFunc(see(id).Labels, func(l model.ConfigItem) bool { return l.Name == name })
	}
	setLabels := func(p model.ProjectDetail, id uuid.UUID, names ...string) {
		t.Helper()
		c, err := config.Project(ctx, orgs["a"], users["lead"].ID, p.UUID)
		must(err)
		uuids := []uuid.UUID{}
		for _, it := range c.Labels.Items {
			if slices.Contains(names, it.Name) {
				uuids = append(uuids, it.UUID)
			}
		}
		v := see(id).Version
		_, _, err = tasks.Update(ctx, orgs["a"], users["lead"].ID, id, model.TaskInput{Version: &v, LabelUUIDs: &uuids})
		must(err)
	}
	// deliver gives new outbox events to the runner, also those the rules
	// write, and returns how many there were. Every event comes twice, as it
	// may in production.
	var last int64
	must(pool.QueryRow(ctx, "SELECT COALESCE(max(id), 0) FROM outbox_events").Scan(&last))
	deliver := func() (n int) {
		t.Helper()
		for {
			rows, err := pool.Query(ctx, `SELECT id, event_name, payload FROM outbox_events
				WHERE id > $1 AND organization_id = $2 AND event_name LIKE 'work.task.%' ORDER BY id`, last, orgs["a"])
			must(err)
			batch := []events.Event{}
			for rows.Next() {
				var raw []byte
				var name string
				must(rows.Scan(&last, &name, &raw))
				ev, err := outbox.UnmarshalEnvelope(name, raw)
				must(err)
				batch = append(batch, ev)
			}
			must(rows.Err())
			if len(batch) == 0 {
				return n
			}
			if n += len(batch); n > 60 {
				t.Fatal("the rules do not stop")
			}
			for _, ev := range batch {
				if slices.Contains([]string{events.WorkTaskCreated, events.WorkTaskUpdated, events.WorkTaskExternal}, ev.Name) {
					must(runner.Handle(ctx, ev))
					must(runner.Handle(ctx, ev))
				}
			}
		}
	}

	// Managers of the scope only; a project shows the rules of its department.
	urgent := rule("Acil işler", model.TriggerLabelAdded, when("added_labels", "contains", "Acil"), obj{"type": "assign_user", "target_uuid": users["ali"].Uuid})
	call("eda", "a", post, mobRules, urgent, 403, nil)
	call("ali", "a", get, mobRules, nil, 403, nil)
	call("outsider", "a", get, mobRules, nil, 404, nil)
	call("pm", "a", post, deptRules, urgent, 403, nil)
	call("outsider", "a", get, deptRules, nil, 403, nil)
	call("admin", "b", get, mobRules, nil, 404, nil)
	call("admin", "b", get, deptRules, nil, 404, nil)
	call("pm", "a", get, "/scopes/team/"+mob.UUID.String()+"/automations", nil, 404, nil)
	assign := add("pm", mobRules, urgent)
	if len(assign.People) != 1 || assign.People[0].UUID != users["ali"].Uuid {
		t.Fatalf("people = %+v", assign.People)
	}
	if assign.Owner.UUID != users["pm"].Uuid || assign.Paused || !assign.CanEdit || assign.Scope.UUID != mob.UUID {
		t.Fatalf("rule = %+v", assign)
	}
	hata := add("lead", deptRules, rule("Hata yüksek", model.TriggerLabelAdded, when("added_labels", "contains", "Hata"), obj{"type": "set_priority", "value": "Yüksek"}))
	var list []model.Automation
	call("pm", "a", get, mobRules, nil, 200, &list)
	if len(list) != 2 || list[0].UUID != assign.UUID || !list[0].CanEdit || list[1].UUID != hata.UUID || list[1].CanEdit || list[1].Scope.Name != "Yazılım" {
		t.Fatalf("list = %+v", list)
	}
	if call("lead", "a", get, deptRules, nil, 200, &list); len(list) != 1 {
		t.Fatalf("department list = %+v", list)
	}
	one := "/automations/" + hata.UUID.String()
	call("pm", "a", put, one, urgent, 404, nil)
	call("pm", "a", patch, one, obj{"enabled": false}, 404, nil)
	call("pm", "a", del, one, nil, 404, nil)
	call("pm", "a", get, one+"/runs", nil, 404, nil)
	call("admin", "b", del, one, nil, 404, nil)

	// What a rule may say.
	note := obj{"type": "add_comment", "content": "x"}
	for i, bad := range []obj{
		rule(" ", model.TriggerTaskCreated, all, note),
		rule("x", "conversation.created", all, note),
		rule("x", model.TriggerTaskCreated, obj{}, note),
		rule("x", model.TriggerTaskCreated, when("contact.email", "eq", "x"), note),
		rule("x", model.TriggerTaskCreated, all),
		rule("x", model.TriggerTaskCreated, all, obj{"type": "call_webhook", "target_uuid": uuid.New()}),
		rule("x", model.TriggerTaskCreated, all, obj{"type": "add_label", "value": "Yok"}),
		rule("x", model.TriggerTaskCreated, all, obj{"type": "add_comment", "content": " "}),
		rule("x", model.TriggerTaskCreated, all, obj{"type": "assign_user", "target_uuid": users["outsider"].Uuid}),
		rule("x", model.TriggerTaskCreated, all, obj{"type": "assign_user", "target_uuid": uuid.New()}),
	} {
		raw, _ := json.Marshal(bad)
		t.Logf("bad rule %d: %s", i, raw)
		call("pm", "a", post, mobRules, bad, 400, nil)
	}

	// The definition of done: label X assigns to Y. Another label does not, nor
	// does a change of labels while X is already there.
	first := task(mob, "Giriş")
	setLabels(mob, first, "Bak")
	deliver()
	if see(first).Assignee != nil {
		t.Fatal("another label assigned the task")
	}
	setLabels(mob, first, "Bak", "Acil")
	deliver()
	if a := see(first).Assignee; a == nil || a.UUID != users["ali"].Uuid {
		t.Fatalf("assignee = %+v", a)
	}
	var runs []model.AutomationRun
	call("pm", "a", get, "/automations/"+assign.UUID.String()+"/runs", nil, 200, &runs)
	if len(runs) != 1 || runs[0].Status != "succeeded" || runs[0].Task == nil || runs[0].Task.Code != "MOB-1" {
		t.Fatalf("runs = %+v", runs)
	}
	v := see(first).Version
	_, _, err = tasks.Update(ctx, orgs["a"], users["lead"].ID, first, model.TaskInput{Version: &v, AssigneeUUID: model.Optional[uuid.UUID]{Set: true}})
	must(err)
	setLabels(mob, first, "Acil")
	deliver()
	if see(first).Assignee != nil {
		t.Fatal("an old label ran the rule")
	}
	acts, _, err := tasks.Activity(ctx, orgs["a"], users["lead"].ID, first, 50, 0)
	must(err)
	automated := slices.DeleteFunc(acts, func(a model.TaskActivity) bool { return !a.Automated })
	if len(automated) != 1 || automated[0].Actor == nil || automated[0].Actor.UUID != users["pm"].Uuid {
		t.Fatalf("automated = %+v", automated)
	}

	// The rule of the department goes by name in a project with its own labels,
	// and not in a project of nobody it knows.
	other := task(web, "Sayfa")
	setLabels(web, other, "Hata")
	deliver()
	if p := see(other).Priority.Name; p != "Yüksek" {
		t.Fatalf("priority = %s", p)
	}

	// Loops: a rule that undoes itself, and two that call each other.
	add("pm", mobRules, rule("Kendini tetikler", model.TriggerTaskUpdated, when("labels", "contains", "Bak"), obj{"type": "remove_label", "value": "Bak"}, obj{"type": "add_label", "value": "Bak"}))
	loop := task(mob, "Döngü")
	deliver()
	setLabels(mob, loop, "Bak")
	if n := deliver(); n != 3 || !hasLabel(loop, "Bak") { // the change and the two actions
		t.Fatalf("self loop: %d events", n)
	}
	setLabels(mob, loop)
	deliver()
	ping := add("pm", mobRules, rule("Ping", model.TriggerPriorityChanged, when("priority", "eq", "Yüksek"), obj{"type": "set_priority", "value": "Düşük"}))
	add("pm", mobRules, rule("Pong", model.TriggerPriorityChanged, when("priority", "eq", "Düşük"), obj{"type": "set_priority", "value": "Yüksek"}))
	// The label and Hata make two events. On the second Ping and Pong both run,
	// as each reads the task anew; Pong's change calls Ping once more, and then
	// every rule is in the trace.
	setLabels(mob, loop, "Hata")
	if n := deliver(); n != 5 || see(loop).Priority.Name != "Düşük" {
		t.Fatalf("ping pong: %d events, %s", n, see(loop).Priority.Name)
	}

	// Starting labels and an assignee trigger too; comments and notifications.
	add("pm", mobRules, rule("Yeni görev", model.TriggerAssigneeChanged, when("assignee", "exists", nil), obj{"type": "notify", "target_uuid": users["ali"].Uuid, "content": "Bak"}, obj{"type": "add_comment", "content": "Hoş geldin"}))
	title := "Dolu"
	full, err := tasks.Create(ctx, orgs["a"], users["lead"].ID, mob.UUID, model.TaskInput{Title: &title, AssigneeUUID: model.Optional[uuid.UUID]{Set: true, Value: new(users["eda"].Uuid)}})
	must(err)
	deliver()
	if _, n, err := tasks.Comments(ctx, orgs["a"], users["lead"].ID, full.UUID, 10, 0); err != nil || n != 1 || !slices.Equal(sent.to, []int64{users["ali"].ID}) {
		t.Fatalf("comments = %d, notified = %v, %v", n, sent.to, err)
	}

	// A waiting task is not forced on; the reason is kept, and later actions
	// are not done.
	blocker, waiting := task(mob, "Önce"), task(mob, "Sonra")
	_, err = pool.Exec(ctx, `INSERT INTO work_task_dependencies (organization_id, project_id, blocker_id, blocked_id)
		SELECT b.organization_id, b.project_id, b.id, w.id FROM work_tasks b, work_tasks w WHERE b.uuid = $1 AND w.uuid = $2`, blocker, waiting)
	must(err)
	done := add("pm", mobRules, rule("Dış olayda bitir", model.TriggerExternal, obj{"all": []any{when("external.source", "eq", "github"), when("external.name", "eq", "pull_request.merged")}},
		obj{"type": "set_status", "value": "Bitti"}, obj{"type": "add_label", "value": "Bak"}))
	external := func(id uuid.UUID, name string) {
		t.Helper()
		row, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: orgs["a"], Uuid: id})
		must(err)
		must(usecase.ExternalTaskEvent(ctx, q, row, "github", name))
		deliver()
	}
	external(waiting, "pull_request.merged")
	external(blocker, "pull_request.opened")
	if see(waiting).Status.Name == "Bitti" || hasLabel(waiting, "Bak") || see(blocker).Status.Name == "Bitti" {
		t.Fatal("a waiting task or another event went through")
	}
	external(blocker, "pull_request.merged")
	if see(blocker).Status.Name != "Bitti" || !hasLabel(blocker, "Bak") {
		t.Fatal("the external event did nothing")
	}
	call("pm", "a", get, "/automations/"+done.UUID.String()+"/runs", nil, 200, &runs)
	if len(runs) != 2 || runs[0].Error != "" || runs[1].Status != "failed" || runs[1].Error != model.RunBlocked {
		t.Fatalf("runs = %+v", runs)
	}

	// Off, and saved by somebody else.
	call("pm", "a", patch, "/automations/"+ping.UUID.String(), obj{}, 400, nil)
	call("pm", "a", patch, "/automations/"+ping.UUID.String(), obj{"enabled": false}, 200, &ping)
	call("lead", "a", patch, "/automations/"+ping.UUID.String(), obj{"enabled": false}, 200, &ping)
	if ping.Enabled || ping.Owner.UUID != users["pm"].Uuid {
		t.Fatalf("switched = %+v", ping)
	}

	// A rule reaches as far as its owner: when pm is no manager any more, it
	// rests until a manager saves it.
	_, _, err = projects.SetMember(ctx, orgs["a"], users["lead"].ID, mob.UUID, users["pm"].Uuid, model.MemberInput{Role: authz.Editor})
	must(err)
	rest := task(mob, "Dinlenen")
	setLabels(mob, rest, "Acil")
	deliver()
	if see(rest).Assignee != nil {
		t.Fatal("the rule of a former manager ran")
	}
	call("lead", "a", get, mobRules, nil, 200, &list)
	if !list[0].Paused {
		t.Fatalf("paused = %+v", list[0])
	}
	call("lead", "a", put, "/automations/"+assign.UUID.String(), urgent, 200, &assign)
	setLabels(mob, rest)
	setLabels(mob, rest, "Acil")
	deliver()
	if assign.Owner.UUID != users["lead"].Uuid || assign.Paused || see(rest).Assignee == nil {
		t.Fatalf("taken over = %+v", assign)
	}

	// Private projects are closed to a manager of the department who is not on
	// them; the rule leaves no trace of their tasks.
	must(az.Write(ctx, q, orgs["a"], []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: dept.ID}, Relation: authz.Manager, Subject: authz.User(users["eda"].ID)}}, nil))
	secret := newProject("GIZ", "private")
	quiet := add("eda", deptRules, rule("Her görev", model.TriggerTaskCreated, all, note))
	hidden := task(secret, "Gizli")
	deliver()
	if _, n, err := tasks.Comments(ctx, orgs["a"], users["lead"].ID, hidden, 10, 0); err != nil || n != 0 {
		t.Fatalf("comments on a private task = %d, %v", n, err)
	}
	if call("eda", "a", get, "/automations/"+quiet.UUID.String()+"/runs", nil, 200, &runs); len(runs) != 0 {
		t.Fatalf("runs = %+v", runs)
	}

	// Module off: nothing runs and the routes are gone.
	enabled[orgs["a"]] = false
	setLabels(mob, first)
	setLabels(mob, first, "Acil")
	deliver()
	if see(first).Assignee != nil {
		t.Fatal("a rule ran with the module off")
	}
	call("lead", "a", get, mobRules, nil, 404, nil)
	enabled[orgs["a"]] = true

	// The rules of the inbox do not know them.
	if n, err := q.CountAutomationRules(ctx, orgs["a"]); err != nil || n != 0 {
		t.Fatalf("the inbox counts %d rules of tasks, %v", n, err)
	}
	call("eda", "a", del, "/automations/"+quiet.UUID.String(), nil, 200, nil)
	call("eda", "a", del, "/automations/"+quiet.UUID.String(), nil, 404, nil)

	// An archived project is read-only.
	_, _, err = projects.SetArchived(ctx, orgs["a"], users["lead"].ID, mob.UUID, true)
	must(err)
	call("lead", "a", get, mobRules, nil, 200, nil)
	call("lead", "a", post, mobRules, urgent, 409, nil)
	call("lead", "a", del, "/automations/"+assign.UUID.String(), nil, 409, nil)

	// One event and one entry in both logs per change.
	const changes = 8 + 2 + 1 // created; put and patch; deleted
	for _, sql := range []string{
		"SELECT count(*) FROM outbox_events WHERE organization_id = $1 AND event_name LIKE 'work.automation.%'",
		"SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND resource = 'work.automations'",
		"SELECT count(*) FROM activity_events WHERE organization_id = $1 AND resource = 'work.automations'",
	} {
		var n int
		must(pool.QueryRow(ctx, sql, orgs["a"]).Scan(&n))
		if n != changes {
			t.Errorf("%s = %d, want %d", sql, n, changes)
		}
	}
}
