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

// seedReports writes today's numbers, so that reports open filled (TMS-78).
func (s *seeder) seedReports(ctx context.Context) error {
	_, err := s.q.RefreshWorkReports(ctx, db.RefreshWorkReportsParams{
		Day: pgtype.Date{Time: time.Now().UTC(), Valid: true}, OrganizationID: i8(s.org.ID),
	})
	return err
}
