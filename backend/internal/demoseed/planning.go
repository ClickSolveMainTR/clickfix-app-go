package demoseed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
)

// demoSprint is the running sprint of the demo portal (TMS-32).
var demoSprint = struct {
	project, name, goal string
	points              map[string]int32
}{
	project: "MP", name: "Sprint 1", goal: "Portal talep akışını sadeleştirmek",
	points: map[string]int32{
		"Talep ekranını sadeleştir":                 5,
		"Yeni talep formunun taslağı":               3,
		"PDF indirme bazı faturalarda hata veriyor": 2,
		"Portal giriş metinleri":                    1,
	},
}

// demoTimeEntries are manual entries of demoTasks (TMS-31); daysAgo 0 is today.
var demoTimeEntries = []struct {
	task, user, note string
	daysAgo, minutes int
}{
	{task: "Portal giriş metinleri", user: "elif.kara", note: "Metinler güncellendi", daysAgo: 3, minutes: 90},
	{task: "Yeni talep formunun taslağı", user: "burak.sahin", note: "İlk taslak", daysAgo: 2, minutes: 150},
	{task: "Fatura listesinde tarih filtresi", user: "burak.sahin", note: "Filtre denemesi", daysAgo: 1, minutes: 60},
}

// demoMonitor is an Uptime Kuma link of the live portal (TMS-57). ClickFix
// monitors are not seeded: they would probe real URLs.
const (
	demoMonitorProject = "MP"
	demoMonitorName    = "Demo portal canlı"
)

// seedPlanning adds the sprint with story points, the time entries and the
// environment monitor.
func (s *seeder) seedPlanning(ctx context.Context, tx pgx.Tx) error {
	project := s.projects[demoSprint.project]
	now := time.Now().UTC()
	today := now.Truncate(24 * time.Hour)
	sprint, err := s.q.CreateWorkSprint(ctx, db.CreateWorkSprintParams{
		OrganizationID: s.org.ID, ProjectID: project.ID, Name: demoSprint.name, Goal: demoSprint.goal,
		StartDate: pgtype.Date{Time: today.AddDate(0, 0, -5), Valid: true},
		EndDate:   pgtype.Date{Time: today.AddDate(0, 0, 8), Valid: true},
		CreatedBy: project.CreatedBy,
	})
	if err != nil {
		return err
	}
	var ids []int64
	for title, points := range demoSprint.points {
		id := s.tasks[title].ID
		if _, err := tx.Exec(ctx, `UPDATE work_tasks SET story_points = $1 WHERE organization_id = $2 AND id = $3`, points, s.org.ID, id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := s.q.SetWorkTaskSprint(ctx, db.SetWorkTaskSprintParams{OrganizationID: s.org.ID, SprintID: i8(sprint.ID), TaskIds: ids}); err != nil {
		return err
	}
	if err := s.q.StartWorkSprint(ctx, db.StartWorkSprintParams{OrganizationID: s.org.ID, ID: sprint.ID}); err != nil {
		return err
	}

	// The trigger logged everything now; put it back to the start of the sprint,
	// with the done tasks finished two days ago, so the burndown has a line.
	// The log is replayed by id, so the later rows are inserted after.
	if _, err := tx.Exec(ctx, `UPDATE work_sprint_log SET done = FALSE, at = now() - interval '5 days'
		WHERE organization_id = $1 AND sprint_id = $2`, s.org.ID, sprint.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO work_sprint_log (organization_id, project_id, sprint_id, task_id, in_scope, done, points, at)
		SELECT t.organization_id, t.project_id, t.sprint_id, t.id, TRUE, TRUE, COALESCE(t.story_points, 0), now() - interval '2 days'
		FROM work_tasks t
		JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.status_id AND i.category = 'done'
		WHERE t.organization_id = $1 AND t.sprint_id = $2`, s.org.ID, sprint.ID); err != nil {
		return err
	}

	for _, e := range demoTimeEntries {
		task := s.tasks[e.task]
		ended := now.AddDate(0, 0, -e.daysAgo)
		if _, err := s.q.CreateWorkTimeEntry(ctx, db.CreateWorkTimeEntryParams{
			OrganizationID: s.org.ID, ProjectID: task.ProjectID, TaskID: task.ID, UserID: s.users[e.user].ID,
			StartedAt: pgtype.Timestamptz{Time: ended.Add(-time.Duration(e.minutes) * time.Minute), Valid: true},
			EndedAt:   pgtype.Timestamptz{Time: ended, Valid: true},
			Note:      e.note, Manual: true,
		}); err != nil {
			return err
		}
	}

	monitored := s.projects[demoMonitorProject]
	if _, err := tx.Exec(ctx, `
		INSERT INTO work_environment_monitors (organization_id, project_id, environment_id, provider, external_name)
		SELECT organization_id, project_id, id, 'uptime_kuma', $3 FROM work_project_environments
		WHERE organization_id = $1 AND project_id = $2 AND kind = 'prod'`,
		s.org.ID, monitored.ID, demoMonitorName); err != nil {
		return err
	}
	return audit.Append(ctx, s.q, s.org.ID, audit.Entry{
		Actor: audit.User(project.CreatedBy.Int64), Action: model.SprintResource + ".created", Resource: model.SprintResource,
		ResourceUUID: sprint.Uuid, Payload: map[string]any{},
	})
}

// demoReportDays is how far back the trend of the dashboards goes.
const demoReportDays = 14

// seedReports writes today's numbers, so that reports open filled (TMS-78), and
// what the dashboards also read (TMS-79): the days before and how the SLA
// clocks of the requests ended.
func (s *seeder) seedReports(ctx context.Context, tx pgx.Tx) error {
	today := pgtype.Date{Time: time.Now().UTC(), Valid: true}
	if _, err := s.q.RefreshWorkReports(ctx, db.RefreshWorkReportsParams{Day: today, OrganizationID: i8(s.org.ID)}); err != nil {
		return err
	}
	// Further back there was a little more to do and less done.
	if _, err := tx.Exec(ctx, `
		INSERT INTO work_report_daily (organization_id, project_id, day, category, tasks, points, seconds)
		SELECT r.organization_id, r.project_id, r.day - n, r.category,
		       CASE r.category WHEN 'done' THEN GREATEST(r.tasks - n / 4, 0)
		                       WHEN 'todo' THEN r.tasks + CASE WHEN r.tasks > 0 THEN n / 5 ELSE 0 END
		                       ELSE r.tasks END,
		       r.points, r.seconds
		FROM work_report_daily r CROSS JOIN generate_series(1, $3::int - 1) AS n
		WHERE r.organization_id = $1 AND r.day = $2`, s.org.ID, today, demoReportDays); err != nil {
		return err
	}
	// Every third clock was breached; a request still open has no resolution yet.
	_, err := tx.Exec(ctx, `
		WITH requests AS (
			SELECT r.conversation_id, c.status, row_number() OVER (ORDER BY r.conversation_id)::int AS n
			FROM work_requests r
			JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id
			WHERE r.organization_id = $1
		)
		INSERT INTO conversation_sla_metrics (organization_id, conversation_id, metric, target_seconds, started_at, resumed_at, completed_at, breached_at)
		SELECT $1, q.conversation_id, m.metric, 3600, e.at - interval '1 hour', e.at - interval '1 hour', e.at,
		       CASE WHEN q.n % 3 = 0 THEN e.at END
		FROM requests q
		CROSS JOIN (VALUES ('first_response'), ('resolution')) AS m (metric)
		CROSS JOIN LATERAL (SELECT now() - make_interval(days => q.n % 6, hours => 1) AS at) e
		WHERE m.metric = 'first_response' OR q.status <> 'open'
		ON CONFLICT (conversation_id, metric) DO UPDATE
		SET completed_at = EXCLUDED.completed_at, breached_at = EXCLUDED.breached_at`, s.org.ID)
	return err
}
