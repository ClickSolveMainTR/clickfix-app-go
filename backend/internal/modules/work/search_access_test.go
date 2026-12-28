package work_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
	orgrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/repository"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	searchusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/search/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	worksearch "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/search"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine/meilitest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestOrganizationSearchOfWork runs the organization search over every kind of
// record of work management (TMS-77): who finds what, what an index that is
// behind still shows, and what the prune removes. Every record holds the same
// word, so a person finds everything the filter and the last check let them.
func TestOrganizationSearchOfWork(t *testing.T) {
	searchScenario(t, meilitest.New(t).Config())
}

// TestOrganizationSearchOfWorkMeilisearch is the same against a real server.
func TestOrganizationSearchOfWorkMeilisearch(t *testing.T) {
	host := os.Getenv("TEST_MEILI_HOST")
	if host == "" {
		t.Skip("TEST_MEILI_HOST not set")
	}
	searchScenario(t, config.SearchConfig{
		Enabled: true, Driver: "meilisearch", MeiliHost: host, MeiliKey: os.Getenv("TEST_MEILI_KEY"),
		IndexPrefix: "test_" + uuid.NewString()[:8],
	})
}

func searchScenario(t *testing.T, cfg config.SearchConfig) {
	const word = "zebra"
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		must(err)
	}

	// boss owns both organizations, lead manages Yazılım, eda edits the private
	// project, dep is a member of Yazılım without a role, out has nothing.
	suffix := uuid.NewString()[:8]
	users, names, userIDs := map[string]db.User{}, []string{"boss", "lead", "eda", "dep", "out"}, []int64{}
	for _, name := range names {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "osearch-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		must(err)
		users[name], userIDs = u, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgIDs := []orgmodel.Organization{}, []int64{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Osearch " + name + suffix, OwnerUserID: users["boss"].ID})
		must(err)
		orgs, orgIDs = append(orgs, o), append(orgIDs, o.ID)
	}
	t.Cleanup(func() {
		for _, sql := range []string{"DELETE FROM outbox_events WHERE organization_id = ANY($1)", "DELETE FROM activity_events WHERE organization_id = ANY($1)", "DELETE FROM organizations WHERE id = ANY($1)"} {
			if _, err := pool.Exec(ctx, sql, orgIDs); err != nil {
				t.Error(err)
			}
		}
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = ANY($1)", userIDs)
	})
	org := orgs[0].ID
	for _, name := range names[1:] {
		_, err := orgSvc.AddMember(ctx, orgs[0].UUID, users[name].Uuid, "agent")
		must(err)
	}
	az, err := authz.New(pool, q, nil, "test")
	must(err)
	software, err := q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org, Name: "Yazılım", AiEnabled: true})
	must(err)
	must(az.Write(ctx, q, org, []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: software.ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}}, nil))
	exec(`INSERT INTO department_members (organization_id, department_id, user_id) VALUES ($1, $2, $3)`, org, software.ID, users["dep"].ID)

	client := searchengine.NewClient(cfg, nil)
	// indexed asks the index itself; a delete of one document is not waited for.
	indexed := func(spec, id string) bool {
		t.Helper()
		ids, err := client.IDs(ctx, spec, 0, 1000)
		must(err)
		return slices.Contains(ids, id)
	}
	gone := func(spec, id string) bool {
		t.Helper()
		for range 50 {
			if !indexed(spec, id) {
				return true
			}
			time.Sleep(100 * time.Millisecond)
		}
		return false
	}
	index := worksearch.New(q, az)
	registry := searchengine.NewRegistry(index.Adapters()...)
	index.Indexer = searchengine.NewIndexer(client, registry, nil, nil)

	gate := usecase.New(stubEntitlements{enabled: map[int64]bool{org: true, orgs[1].ID: true}})
	projects := usecase.NewProjects(pool, q, az, az)
	tasks := usecase.NewTasks(projects)
	channels := usecase.NewChannels(pool, q, az)
	pages := usecase.NewPages(projects).WithNoteIndex(index.Indexer)
	search := searchusecase.New(client, registry, nil).WithConversationAccess(q).
		WithWorkAccess(usecase.NewSearchAccess(gate, projects, channels, az))

	lead := users["lead"].ID
	key, projectName, private := "SIR", word+" projesi", "private"
	project, err := projects.Create(ctx, org, lead, model.ProjectInput{Key: &key, Name: &projectName, Privacy: &private, OwnerDepartmentUUID: &software.Uuid})
	must(err)
	_, _, err = projects.SetMember(ctx, org, lead, project.UUID, users["eda"].Uuid, model.MemberInput{Role: authz.Editor})
	must(err)
	title := word
	task, err := tasks.Create(ctx, org, lead, project.UUID, model.TaskInput{Title: &title})
	must(err)

	// A request of the project: a conversation nobody is assigned to.
	var conversation uuid.UUID
	must(pool.QueryRow(ctx, `WITH c AS (INSERT INTO contacts (organization_id, name) VALUES ($1, 'Ayşe') RETURNING id),
		v AS (INSERT INTO conversations (organization_id, number, contact_id, channel_type, source, subject)
			SELECT $1, 1, c.id, 'web', 'inbound', 'zebra iadesi' FROM c RETURNING id, uuid),
		r AS (INSERT INTO work_requests (organization_id, conversation_id, project_id)
			SELECT $1, v.id, p.id FROM v, work_projects p WHERE p.uuid = $2)
		SELECT uuid FROM v`, org, project.UUID).Scan(&conversation))

	wiki, err := pages.Create(ctx, org, lead, model.PageInput{Scope: model.PageProject, ProjectUUID: &project.UUID, Title: "zebra proje wikisi"})
	must(err)
	handbook, err := pages.Create(ctx, org, lead, model.PageInput{Scope: model.PageDepartment, DepartmentUUID: &software.Uuid, Title: "zebra departman wikisi"})
	must(err)
	note, err := pages.Create(ctx, org, users["eda"].ID, model.PageInput{Scope: model.PagePersonal, Title: "zebra not"})
	must(err)
	below, err := pages.Create(ctx, org, users["eda"].ID, model.PageInput{Scope: model.PagePersonal, ParentUUID: &note.UUID, Title: "zebra alt not"})
	must(err)

	say := func(who, scope string, id uuid.UUID, body string) (model.Channel, model.ChannelMessage) {
		t.Helper()
		ch, _, err := channels.Open(ctx, org, users[who].ID, model.OpenChannelInput{Scope: scope, UUID: id})
		must(err)
		msg, err := channels.PostMessage(ctx, org, users[who].ID, ch.UUID, model.PostChannelMessageInput{Body: body, ClientID: uuid.New()})
		must(err)
		return ch, msg
	}
	projectChannel, projectMessage := say("eda", authz.TypeProject, project.UUID, "zebra proje mesajı")
	_, departmentMessage := say("dep", authz.TypeDepartment, software.Uuid, "zebra departman mesajı")

	// The index follows the events of the use cases.
	consumer, handled := index.Consumer(), int64(0)
	deliver := func() {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT id, event_name, payload FROM outbox_events WHERE organization_id = $1 AND id > $2 AND event_name = ANY($3) ORDER BY id`, org, handled, consumer.Events)
		must(err)
		type event struct {
			name string
			raw  []byte
		}
		var pending []event
		for rows.Next() {
			var e event
			must(rows.Scan(&handled, &e.name, &e.raw))
			pending = append(pending, e)
		}
		must(rows.Err())
		for _, e := range pending {
			ev, err := outbox.UnmarshalEnvelope(e.name, e.raw)
			must(err)
			must(consumer.Handle(ctx, ev))
		}
	}
	deliver()

	kinds := map[string]string{
		task.UUID.String(): "task", project.UUID.String(): "project", conversation.String(): "request",
		wiki.UUID.String(): "wiki", handbook.UUID.String(): "handbook", note.UUID.String(): "note", below.UUID.String(): "below",
		projectMessage.UUID.String(): "projectMessage", departmentMessage.UUID.String(): "departmentMessage",
	}
	findIn := func(org int64, name string, permissions ...string) []string {
		t.Helper()
		if permissions == nil {
			permissions = []string{rbac.PermTenantWorkAccess, rbac.PermTenantConversationsRead}
		}
		scope := orgctx.Scope{ID: org, Permissions: permissions}
		got := []string{}
		for _, hit := range search.TenantSearch(ctx, scope, users[name].ID, word, "", 50) {
			got = append(got, kinds[hit.ID])
		}
		slices.Sort(got)
		return got
	}
	finds := func(what, name string, want ...string) {
		t.Helper()
		slices.Sort(want)
		if got := findIn(org, name); !slices.Equal(got, want) {
			t.Errorf("%s: %s finds %v, want %v", what, name, got, want)
		}
	}

	all := []string{"project", "task", "request", "wiki", "projectMessage"}
	// The owner of the organization has no role on the department: the screen
	// does not show them its wiki either.
	finds("start", "boss", all...)
	finds("start", "lead", append(slices.Clone(all), "handbook")...)
	finds("start", "eda", append(slices.Clone(all), "note", "below")...)
	finds("start", "dep", "handbook", "departmentMessage")
	finds("start", "out")

	if got := findIn(orgs[1].ID, "boss"); len(got) != 0 {
		t.Errorf("the other organization finds %v", got)
	}
	if got := findIn(org, "eda", rbac.PermTenantConversationsRead); len(got) != 0 {
		t.Errorf("without tenant.work.access: %v", got)
	}
	// A request is a conversation: without the inbox it is not found.
	if got := findIn(org, "eda", rbac.PermTenantWorkAccess); slices.Contains(got, "request") || !slices.Contains(got, "task") {
		t.Errorf("without the inbox: %v", got)
	}
	if hits := search.TenantSearch(ctx, orgctx.Scope{ID: org, Permissions: []string{rbac.PermTenantWorkAccess}}, users["eda"].ID, word, worksearch.SpecNotes, 50); len(hits) != 2 || !strings.HasPrefix(hits[0].Href, "/work/pages?page=") {
		t.Errorf("notes asked by name = %+v", hits)
	}
	// Nothing of the labels reaches the caller, and links open the record.
	for spec, want := range map[string]string{
		worksearch.SpecRequests: "/inbox?status=all&c=" + conversation.String(),
		worksearch.SpecPages:    "/work/projects/" + project.UUID.String() + "?tab=wiki&page=" + wiki.UUID.String(),
		worksearch.SpecMessages: "/work/channels?channel=" + projectChannel.UUID.String(),
	} {
		hits := search.TenantSearch(ctx, orgctx.Scope{ID: org, Permissions: []string{rbac.PermTenantWorkAccess, rbac.PermTenantConversationsRead}}, users["eda"].ID, word, spec, 50)
		if len(hits) != 1 || hits[0].Href != want {
			t.Errorf("%s = %+v, want href %s", spec, hits, want)
		}
	}

	// A renamed conversation renames its request. The inbox writes the event as
	// conversations.updated, and the dispatcher delivers it under that name.
	exec("UPDATE conversations SET subject = 'zebra değişim' WHERE uuid = $1", conversation)
	renamed := events.New(events.ConversationsUpdated).WithTenant(org).WithEntity("conversation", nil, &conversation).
		WithPayload(map[string]any{"change": "subject_changed"})
	if !slices.Contains(consumer.Events, renamed.Name) {
		t.Errorf("the index does not listen to %s", renamed.Name)
	}
	must(consumer.Handle(ctx, renamed))
	if hits := search.TenantSearch(ctx, orgctx.Scope{ID: org, Permissions: []string{rbac.PermTenantWorkAccess, rbac.PermTenantConversationsRead}}, users["eda"].ID, word, worksearch.SpecRequests, 50); len(hits) != 1 || hits[0].Title != "#1 · zebra değişim" {
		t.Errorf("renamed request = %+v", hits)
	}

	// A note that is thrown away leaves the index with what is below it, and
	// comes back with it.
	_, err = pages.Delete(ctx, org, users["eda"].ID, note.UUID)
	must(err)
	if !gone(worksearch.SpecNotes, below.UUID.String()) {
		t.Error("a note in the trash is still indexed")
	}
	_, err = pages.Restore(ctx, org, users["eda"].ID, note.UUID)
	must(err)
	if !indexed(worksearch.SpecNotes, below.UUID.String()) {
		t.Error("a restored note is not indexed")
	}
	_, err = pages.Delete(ctx, org, lead, wiki.UUID)
	must(err)
	finds("trashed, index behind", "boss", "project", "task", "request", "projectMessage")
	_, err = pages.Restore(ctx, org, lead, wiki.UUID)
	must(err)
	deliver()

	// The index is behind: eda has left the project and the task is deleted,
	// but no event was delivered yet.
	_, err = tasks.Delete(ctx, org, lead, task.UUID)
	must(err)
	finds("deleted task, index behind", "boss", "project", "request", "wiki", "projectMessage")
	must(projects.RemoveMember(ctx, org, lead, project.UUID, users["eda"].Uuid))
	finds("left the project, index behind", "eda", "note", "below")
	deliver()
	finds("left the project", "eda", "note", "below")

	// A deleted message is gone at once; retention deletes without an event.
	must(channels.DeleteMessage(ctx, org, users["dep"].ID, mustChannel(t, pool, departmentMessage.UUID), departmentMessage.UUID))
	finds("deleted message", "dep", "handbook")
	deliver()
	exec("DELETE FROM internal_messages WHERE uuid = $1", projectMessage.UUID)
	exec("DELETE FROM work_pages WHERE uuid = $1", below.UUID)
	if !indexed(worksearch.SpecMessages, projectMessage.UUID.String()) {
		t.Fatal("the message should still be indexed")
	}
	for _, spec := range worksearch.Specs() {
		if _, err := index.Indexer.Prune(ctx, spec); err != nil {
			t.Fatalf("prune %s: %v", spec, err)
		}
	}
	if !gone(worksearch.SpecMessages, projectMessage.UUID.String()) || !gone(worksearch.SpecNotes, below.UUID.String()) {
		t.Error("the prune left deleted records")
	}
	if !indexed(worksearch.SpecNotes, note.UUID.String()) || !indexed(worksearch.SpecPages, wiki.UUID.String()) {
		t.Error("the prune removed records that exist")
	}
}

func mustChannel(t *testing.T, pool *pgxpool.Pool, message uuid.UUID) uuid.UUID {
	t.Helper()
	var channel uuid.UUID
	err := pool.QueryRow(context.Background(), `SELECT t.uuid FROM internal_messages m JOIN internal_threads t ON t.id = m.thread_id WHERE m.uuid = $1`, message).Scan(&channel)
	if err != nil {
		t.Fatal(err)
	}
	return channel
}
