package usecase

import (
	"context"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// maxCalendarDays covers a month grid and the agenda with room to spare.
	maxCalendarDays = 100
	// maxCalendarTasks keeps one answer readable.
	maxCalendarTasks = 1000
)

// Calendar is the use case of the calendar (TMS-35). It shows what belongs to
// the projects the caller may see; it changes nothing.
type Calendar struct {
	projects *Projects
}

// NewCalendar builds the use case.
func NewCalendar(projects *Projects) *Calendar { return &Calendar{projects: projects} }

// List returns the items between from (inclusive) and to (exclusive). With a
// project only that one, else every project that is not archived.
func (s *Calendar) List(ctx context.Context, org, user int64, from, to string, project *uuid.UUID) (model.Calendar, error) {
	out := model.Calendar{Items: []model.CalendarItem{}}
	first, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return out, invalid("from", "invalid", "from is not a date")
	}
	end, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return out, invalid("to", "invalid", "to is not a date")
	}
	if !end.After(first) || end.Sub(first) > maxCalendarDays*24*time.Hour {
		return out, invalid("to", "invalid", "to is after from and at most 100 days later")
	}

	var ids []int64
	if project != nil {
		p, err := s.projects.load(ctx, org, user, *project, authz.CanView)
		if err != nil {
			return out, err
		}
		ids = []int64{p.ID}
	} else {
		visible, err := s.projects.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
		if err != nil {
			return out, err
		}
		if ids, err = s.projects.q.ListActiveWorkProjectIDs(ctx, db.ListActiveWorkProjectIDsParams{OrganizationID: org, Ids: visible}); err != nil {
			return out, err
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	fromDay, toDay := pgtype.Date{Time: first, Valid: true}, pgtype.Date{Time: end, Valid: true}
	day := func(d pgtype.Date) string { return d.Time.Format(time.DateOnly) }

	sprints, err := s.projects.q.ListWorkCalendarSprints(ctx, db.ListWorkCalendarSprintsParams{OrganizationID: org, Ids: ids, FromDate: fromDay, ToDate: toDay})
	if err != nil {
		return out, err
	}
	for _, r := range sprints {
		out.Items = append(out.Items, model.CalendarItem{
			Kind: model.CalendarSprint, UUID: r.Uuid, ProjectUUID: r.ProjectUuid, ProjectName: r.ProjectName,
			Title: r.Name, StartDate: day(r.StartDate), EndDate: day(r.EndDate), Done: r.Status == model.SprintClosed,
		})
	}
	milestones, err := s.projects.q.ListWorkCalendarMilestones(ctx, db.ListWorkCalendarMilestonesParams{OrganizationID: org, Ids: ids, FromDate: fromDay, ToDate: toDay})
	if err != nil {
		return out, err
	}
	for _, r := range milestones {
		out.Items = append(out.Items, model.CalendarItem{
			Kind: model.CalendarMilestone, UUID: r.Uuid, ProjectUUID: r.ProjectUuid, ProjectName: r.ProjectName,
			Title: r.Name, StartDate: day(r.DueDate), EndDate: day(r.DueDate), Done: r.Done,
		})
	}
	// One more than shown tells whether something is left out.
	tasks, err := s.projects.q.ListWorkCalendarTasks(ctx, db.ListWorkCalendarTasksParams{OrganizationID: org, Ids: ids, FromDate: fromDay, ToDate: toDay, LimitCount: maxCalendarTasks + 1})
	if err != nil {
		return out, err
	}
	if len(tasks) > maxCalendarTasks {
		tasks, out.Truncated = tasks[:maxCalendarTasks], true
	}
	for _, r := range tasks {
		out.Items = append(out.Items, model.CalendarItem{
			Kind: model.CalendarTask, UUID: r.Uuid, ProjectUUID: r.ProjectUuid, ProjectName: r.ProjectName,
			Code: taskCode(r.ProjectKey, r.Number), Title: r.Title, StartDate: day(r.DueDate), EndDate: day(r.DueDate), Done: r.Done,
		})
	}
	return out, nil
}
