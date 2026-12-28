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
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	worksearch "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/search"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine/meilitest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestIndexFollowsEvents runs the consumer on the events the use cases really
// write, against an in-memory index. It is not in the search package: packages
// are tested at the same time, and deleting an organization there can deadlock
// with the scan of the alarm tests here, which reads every organization.
func TestIndexFollowsEvents(t *testing.T) {
	indexScenario(t, meilitest.New(t).Config())
}

// TestIndexFollowsEventsMeilisearch is the same against a real server.
func TestIndexFollowsEventsMeilisearch(t *testing.T) {
	host := os.Getenv("TEST_MEILI_HOST")
	if host == "" {
		t.Skip("TEST_MEILI_HOST not set")
	}
	indexScenario(t, config.SearchConfig{
		Enabled: true, Driver: "meilisearch", MeiliHost: host, MeiliKey: os.Getenv("TEST_MEILI_KEY"),
		IndexPrefix: "test_" + uuid.NewString()[:8],
	})
}

func indexScenario(t *testing.T, cfg config.SearchConfig) {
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

	// boss owns both organizations. lead manages Yazılım, eda is added to the
	// project, ali is in Destek and gets the task by dispatch, out has nothing.
	suffix := uuid.NewString()[:8]
	users, names, userIDs := map[string]db.User{}, []string{"boss", "lead", "eda", "ali", "out"}, []int64{}
	for _, name := range names {
		u, err := q.CreateUser(ctx, db.CreateUserParams{Email: "wsearch-" + name + "-" + suffix + "@example.test", PasswordHash: "x", Name: name, Surname: "T", Status: "active"})
		must(err)
		users[name], userIDs = u, append(userIDs, u.ID)
	}
	orgSvc := orgusecase.New(orgrepository.NewPostgres(pool, q), nil)
	orgs, orgIDs := []orgmodel.Organization{}, []int64{}
	for _, name := range []string{"a", "b"} {
		o, err := orgSvc.CreateOrganization(ctx, orgmodel.CreateOrganizationInput{Name: "Wsearch " + name + suffix, OwnerUserID: users["boss"].ID})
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
	departments := map[string]db.Department{}
	for _, name := range []string{"Yazılım", "Destek"} {
		departments[name], err = q.CreateDepartment(ctx, db.CreateDepartmentParams{OrganizationID: org, Name: name, AiEnabled: true})
		must(err)
	}
	must(az.Write(ctx, q, org, []authz.Tuple{{Object: authz.Object{Type: authz.TypeDepartment, ID: departments["Yazılım"].ID}, Relation: authz.Manager, Subject: authz.User(users["lead"].ID)}}, nil))
	_, err = pool.Exec(ctx, `INSERT INTO department_members (organization_id, department_id, user_id) VALUES ($1, $2, $3)`, org, departments["Destek"].ID, users["ali"].ID)
	must(err)

	index := worksearch.New(q, az)
	client := searchengine.NewClient(cfg, nil)
	index.Indexer = searchengine.NewIndexer(client, searchengine.NewRegistry(index.Adapters()...), nil, nil)
	consumer, handled := index.Consumer(), int64(0)
	// deliver hands the consumer the new events it subscribes to.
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
		if len(pending) == 0 {
			t.Fatal("no event to deliver")
		}
		for _, e := range pending {
			ev, err := outbox.UnmarshalEnvelope(e.name, e.raw)
			must(err)
			must(consumer.Handle(ctx, ev))
		}
	}
	find := func(org int64, name, spec, text string) []searchengine.Hit {
		t.Helper()
		labels, err := az.SubjectLabels(ctx, org, authz.User(users[name].ID))
		must(err)
		hits, err := client.Query(ctx, searchengine.Query{Specs: []string{spec}, Q: text, Filter: searchengine.LabelFilter(org, labels)})
		must(err)
		return hits
	}
	projects := usecase.NewProjects(pool, q, az, az)
	tasks := usecase.NewTasks(projects)
	var project model.ProjectDetail
	// finds checks who finds the project and its task, and that this is who
	// may view the project.
	finds := func(what string, want ...string) {
		t.Helper()
		row, err := q.GetWorkProjectByUUID(ctx, db.GetWorkProjectByUUIDParams{OrganizationID: org, Uuid: project.UUID})
		must(err)
		for _, name := range names {
			may, err := az.Check(ctx, org, authz.User(users[name].ID), authz.CanView, authz.Object{Type: authz.TypeProject, ID: row.ID})
			must(err)
			p, k := len(find(org, name, worksearch.SpecProjects, "Mobil")) == 1, len(find(org, name, worksearch.SpecTasks, "kargo")) == 1
			if in := slices.Contains(want, name); may != in || p != in || k != in {
				t.Errorf("%s: %s may view %v, finds project %v, task %v; want %v", what, name, may, p, k, in)
			}
		}
	}

	lead, software := users["lead"].ID, departments["Yazılım"].Uuid
	projectKey, projectName, restricted := "MOB", "Mobil uygulama", "restricted"
	project, err = projects.Create(ctx, org, lead, model.ProjectInput{Key: &projectKey, Name: &projectName, Privacy: &restricted, OwnerDepartmentUUID: &software})
	must(err)
	title, description := "kargo takibi", strings.Repeat("uzun ", 2000)
	task, err := tasks.Create(ctx, org, lead, project.UUID, model.TaskInput{Title: &title, Description: &description})
	must(err)
	deliver()
	finds("restricted", "boss", "lead")
	hit := find(org, "lead", worksearch.SpecTasks, "kargo")[0]
	if hit.ID != task.UUID.String() || hit.Title != "MOB-1 · kargo takibi" || hit.Subtitle != projectName || hit.Href != "/work/tasks/"+hit.ID {
		t.Errorf("hit = %+v", hit)
	}
	if got := find(orgs[1].ID, "boss", worksearch.SpecTasks, "kargo"); len(got) != 0 {
		t.Errorf("the other organization finds %v", got)
	}
	if got, err := client.Query(ctx, searchengine.Query{Specs: []string{worksearch.SpecTasks}, Q: "kargo", Filter: searchengine.LabelFilter(org, nil)}); err != nil || len(got) != 0 {
		t.Errorf("without labels: %v, %v", got, err)
	}

	// Dispatching shows the task to Destek, but not in their search.
	_, _, err = tasks.Dispatch(ctx, org, lead, task.UUID, departments["Destek"].Uuid)
	must(err)
	deliver()
	finds("dispatched", "boss", "lead")

	set := func(who string, in model.ProjectInput) {
		t.Helper()
		_, err := projects.Update(ctx, org, users[who].ID, project.UUID, in)
		must(err)
		deliver()
	}
	internal, private := "internal", "private"
	set("lead", model.ProjectInput{Privacy: &internal})
	finds("internal", names...)

	_, _, err = projects.SetMember(ctx, org, lead, project.UUID, users["eda"].Uuid, model.MemberInput{Role: authz.Manager})
	must(err)
	deliver()
	must(projects.RemoveMember(ctx, org, users["eda"].ID, project.UUID, users["lead"].Uuid))
	set("eda", model.ProjectInput{Privacy: &private})
	finds("private, without the manager of the department", "boss", "eda")

	renamed := "Mobil 2"
	set("eda", model.ProjectInput{Name: &renamed})
	if hit := find(org, "eda", worksearch.SpecTasks, "kargo")[0]; hit.Subtitle != renamed {
		t.Errorf("task still shows %q", hit.Subtitle)
	}

	// Temporary access that runs out takes the task away as well.
	_, _, err = projects.SetMember(ctx, org, users["eda"].ID, project.UUID, users["out"].Uuid, model.MemberInput{Role: authz.Viewer, Temporary: &model.Temporary{}})
	must(err)
	deliver()
	finds("temporary member", "boss", "eda", "out")
	_, err = pool.Exec(ctx, `UPDATE work_project_members SET starts_at = $3, expires_at = $4 WHERE organization_id = $1 AND user_id = $2`,
		org, users["out"].ID, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour))
	must(err)
	_, err = pool.Exec(ctx, `UPDATE work_relation_tuples SET starts_at = $3, expires_at = $4 WHERE organization_id = $1 AND subject_type = 'user' AND subject_id = $2`,
		org, users["out"].ID, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour))
	must(err)
	_, err = usecase.NewExpiry(pool, q, az, activity.NewRecorder(q, nil)).Sweep(ctx)
	must(err)
	deliver()
	finds("expired member", "boss", "eda")

	// A rebuild gives the same index as the events.
	if _, err := index.Indexer.Rebuild(ctx, "", false); err != nil {
		t.Fatal(err)
	}
	finds("rebuilt", "boss", "eda")

	_, err = tasks.Delete(ctx, org, users["eda"].ID, task.UUID)
	must(err)
	deliver()
	if got := find(org, "boss", worksearch.SpecTasks, "kargo"); len(got) != 0 {
		t.Errorf("deleted task is found: %v", got)
	}
}
