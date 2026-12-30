package notifications_test

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/providers"
	notifusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Who is told about an SLA (TMS-53): the leads and the department managers
// among those who may see the conversation, and nobody of another organization.
func TestSLARecipients(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	id := func(sql string, args ...any) (out int64) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	suffix := uuid.NewString()[:8]
	org := id("INSERT INTO organizations (slug, name) VALUES ($1, 'SLA') RETURNING id", "slar-"+suffix)
	other := id("INSERT INTO organizations (slug, name) VALUES ($1, 'Other') RETURNING id", "slao-"+suffix)
	users := map[string]int64{}
	t.Cleanup(func() {
		bg := context.Background()
		for _, u := range users {
			_, _ = pool.Exec(bg, "DELETE FROM notifications WHERE user_id = $1", u)
		}
		_, _ = pool.Exec(bg, "DELETE FROM organizations WHERE id = ANY($1)", []int64{org, other})
		for _, u := range users {
			_, _ = pool.Exec(bg, "DELETE FROM users WHERE id = $1", u)
		}
	})
	// boss and chief manage the department; chief, an agent, only sees what
	// the team rule shows. far leads another team of the department.
	for name, role := range map[string]string{"agent": "agent", "lead": "agent", "far": "supervisor", "boss": "supervisor", "chief": "agent"} {
		u := id("INSERT INTO users (email, password_hash, name, surname, status) VALUES ($1, 'x', $2, 'S', 'active') RETURNING id", name+"-"+suffix+"@example.test", name)
		users[name] = u
		exec(`INSERT INTO organization_members (organization_id, user_id, role_id)
			SELECT $1, $2, id FROM roles WHERE slug = $3 AND scope = 'tenant' AND organization_id IS NULL`, org, u, role)
	}
	department := func(name string) int64 {
		return id("INSERT INTO departments (organization_id, name) VALUES ($1, $2) RETURNING id", org, name)
	}
	team := func(name string, dep int64, members map[string]string) int64 {
		tm := id("INSERT INTO teams (organization_id, name, department_id) VALUES ($1, $2, $3) RETURNING id", org, name, dep)
		for u, role := range members {
			exec("INSERT INTO team_members (organization_id, team_id, user_id, role) VALUES ($1, $2, $3, $4)", org, tm, users[u], role)
		}
		return tm
	}
	support, sales := department("Destek"), department("Satış")
	first := team("Birinci", support, map[string]string{"agent": "member", "lead": "lead"})
	team("Uzak", support, map[string]string{"agent": "member", "far": "lead"})
	for _, name := range []string{"boss", "chief"} {
		exec(`INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id)
			VALUES ($1, 'department', $2, 'manager', 'user', $3)`, org, support, users[name])
	}
	contact := id("INSERT INTO contacts (organization_id, name) VALUES ($1, 'Müşteri') RETURNING id", org)
	conv := id(`INSERT INTO conversations (organization_id, number, channel_type, contact_id, department_id, assignee_team_id, assignee_user_id)
		VALUES ($1, 1, 'widget', $2, $3, $4, $5) RETURNING id`, org, contact, support, first, users["agent"])

	lookup := notifications.DBLookup{Q: db.New(pool)}
	check := func(what string, leads, managers []string) {
		t.Helper()
		got, err := lookup.SLARecipients(ctx, org, conv)
		if err != nil {
			t.Fatal(err)
		}
		for kind, pair := range map[string][2][]string{"leads": {names(users, got.LeadIDs), leads}, "managers": {names(users, got.ManagerIDs), managers}} {
			if !slices.Equal(pair[0], pair[1]) {
				t.Errorf("%s: %s = %v, want %v", what, kind, pair[0], pair[1])
			}
		}
	}
	check("team conversation", []string{"lead"}, []string{"boss"})
	if got, err := lookup.SLARecipients(ctx, other, conv); err != nil || len(got.LeadIDs)+len(got.ManagerIDs) != 0 {
		t.Errorf("another organization: %+v %v", got, err)
	}

	// The consumer tells each of them once, also when the event comes twice.
	svc := notifusecase.New(db.New(pool), nil, []providers.Provider{providers.InappProvider{}, providers.NoopProvider{Name: "email", Log: slog.Default()}}, slog.Default())
	consumer := notifications.EventConsumer(svc, lookup, nil)
	told := func(event string) (out []string) {
		t.Helper()
		agent := users["agent"]
		ev, err := events.NewDomain(event, org, events.SLAPayload{TargetType: "conversation", TargetID: conv, Metric: "resolution", DueAt: time.Now(), AssigneeUserID: &agent})
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := consumer.Handle(ctx, ev); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := pool.Query(ctx, "SELECT user_id FROM notifications WHERE organization_id = $1 AND channel = 'inapp' AND source_event = $2", org, event)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var ids []int64
		for rows.Next() {
			var u int64
			if err := rows.Scan(&u); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, u)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return names(users, ids)
	}
	if got := told(events.SLAWarning); !slices.Equal(got, []string{"agent", "lead"}) {
		t.Errorf("warned %v", got)
	}
	if got := told(events.SLABreached); !slices.Equal(got, []string{"agent", "boss", "lead"}) {
		t.Errorf("told of the breach %v", got)
	}

	// Without a team: the leads of the assignee's teams who see everything.
	exec("UPDATE conversations SET assignee_team_id = NULL WHERE id = $1", conv)
	check("assigned to a person only", []string{"far"}, []string{"boss"})
	// Everybody sees the shared queue.
	exec("UPDATE conversations SET assignee_user_id = NULL WHERE id = $1", conv)
	check("unassigned", nil, []string{"boss", "chief"})

	// A request without a department belongs to that of its project.
	exec("UPDATE conversations SET department_id = NULL WHERE id = $1", conv)
	check("no department", nil, nil)
	project := id("INSERT INTO work_projects (organization_id, owner_department_id, key, name) VALUES ($1, $2, 'SL', 'SLA') RETURNING id", org, support)
	exec("INSERT INTO work_requests (organization_id, conversation_id, project_id) VALUES ($1, $2, $3)", org, conv, project)
	check("department of the project", nil, []string{"boss", "chief"})
	exec("UPDATE conversations SET department_id = $2 WHERE id = $1", conv, sales)
	check("another department", nil, nil)
	exec("UPDATE conversations SET department_id = $2 WHERE id = $1", conv, support)

	// Expired roles and disabled people do not count.
	exec("UPDATE work_relation_tuples SET starts_at = now() - interval '2 days', expires_at = now() - interval '1 day' WHERE organization_id = $1 AND subject_id = $2", org, users["chief"])
	exec("UPDATE users SET status = 'disabled' WHERE id = $1", users["boss"])
	check("expired and disabled", nil, nil)
	// The role given to a team reaches its members.
	exec(`INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id, subject_relation)
		VALUES ($1, 'department', $2, 'manager', 'team', $3, 'member')`, org, support, first)
	check("a team manages", nil, []string{"agent", "lead"})
}

func names(users map[string]int64, ids []int64) (out []string) {
	for name, id := range users {
		if slices.Contains(ids, id) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}
