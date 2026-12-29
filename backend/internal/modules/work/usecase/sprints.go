package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	maxSprintName = 120
	maxSprintGoal = 1000
	// maxSprintDays keeps a burndown readable.
	maxSprintDays = 366
)

// Sprints is the use case of sprints (TMS-32). Whoever sees a project sees its
// sprints, whoever may edit it sets their scope, a manager opens and closes them.
type Sprints struct {
	tasks *Tasks
	now   func() time.Time
}

// NewSprints builds the use case.
func NewSprints(tasks *Tasks) *Sprints { return &Sprints{tasks: tasks, now: time.Now} }

func (s *Sprints) q() *db.Queries { return s.tasks.projects.q }

// List returns the sprints of a project.
func (s *Sprints) List(ctx context.Context, org, user int64, project uuid.UUID) (model.SprintList, error) {
	out := model.SprintList{Items: []model.Sprint{}, Unit: model.UnitTasks}
	p, err := s.tasks.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return out, err
	}
	if !p.ArchivedAt.Valid {
		check := s.tasks.projects.check
		if out.CanManage, err = check.Check(ctx, org, authz.User(user), authz.CanManage, object(p.ID)); err != nil {
			return out, err
		}
		if out.CanEdit, err = check.Check(ctx, org, authz.User(user), authz.CanEdit, object(p.ID)); err != nil {
			return out, err
		}
	}
	measure, err := s.q().WorkProjectEstimationMeasure(ctx, db.WorkProjectEstimationMeasureParams{OrganizationID: org, ID: p.ID})
	if err != nil {
		return out, err
	}
	if measure == model.MeasureStoryPoints {
		out.Unit = model.UnitPoints
	}
	rows, err := s.q().ListWorkSprints(ctx, db.ListWorkSprintsParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.Items = append(out.Items, toSprint(r))
	}
	return out, nil
}

// load returns the sprint when the caller has the relation on its project.
func (s *Sprints) load(ctx context.Context, org, user int64, id uuid.UUID, relation string) (db.WorkSprint, error) {
	sp, err := getSprint(ctx, s.q(), org, id)
	if err != nil {
		return sp, err
	}
	err = s.tasks.projects.allow(ctx, org, user, sp.ProjectID, relation)
	if errors.Is(err, model.ErrProjectNotFound) {
		err = model.ErrSprintNotFound
	}
	return sp, err
}

func getSprint(ctx context.Context, q *db.Queries, org int64, id uuid.UUID) (db.WorkSprint, error) {
	sp, err := q.GetWorkSprint(ctx, db.GetWorkSprintParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrSprintNotFound
	}
	return sp, err
}

func (s *Sprints) read(ctx context.Context, org, project, id int64) (model.Sprint, error) {
	rows, err := s.q().ListWorkSprints(ctx, db.ListWorkSprintsParams{OrganizationID: org, ProjectID: project, ID: int8Of(id)})
	if err != nil {
		return model.Sprint{}, err
	}
	if len(rows) == 0 {
		return model.Sprint{}, model.ErrSprintNotFound
	}
	return toSprint(rows[0]), nil
}

// Get returns a sprint with its tasks and burndown.
func (s *Sprints) Get(ctx context.Context, org, user int64, id uuid.UUID) (model.SprintDetail, error) {
	out := model.SprintDetail{Tasks: []model.SprintTask{}, Burndown: []model.BurndownDay{}}
	sp, err := s.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return out, err
	}
	if out.Sprint, err = s.read(ctx, org, sp.ProjectID, sp.ID); err != nil {
		return out, err
	}
	p, err := s.q().GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: sp.ProjectID})
	if err != nil {
		return out, err
	}
	tasks, err := s.q().ListWorkSprintTasks(ctx, db.ListWorkSprintTasksParams{OrganizationID: org, SprintID: int8Of(sp.ID)})
	if err != nil {
		return out, err
	}
	for _, r := range tasks {
		t := model.SprintTask{
			UUID: r.Uuid, Code: taskCode(p.Key, r.Number), Title: r.Title,
			StatusName: r.StatusName, StatusCategory: r.StatusCategory.String,
		}
		if r.StoryPoints.Valid {
			t.StoryPoints = &r.StoryPoints.Int16
		}
		if r.AssigneeUuid.Valid {
			t.Assignee = &model.UserRef{UUID: uuid.UUID(r.AssigneeUuid.Bytes), Name: r.AssigneeName.String, Surname: r.AssigneeSurname.String}
		}
		out.Tasks = append(out.Tasks, t)
	}
	log, err := s.q().ListWorkSprintLog(ctx, db.ListWorkSprintLogParams{OrganizationID: org, SprintID: sp.ID})
	if err != nil {
		return out, err
	}
	until := s.now()
	if sp.ClosedAt.Valid {
		until = sp.ClosedAt.Time
	}
	out.Burndown = burndown(sp.StartDate.Time, until.UTC(), sp.ClosedAt, log)
	return out, nil
}

// burndown replays the log day by day, from the start of the sprint up to until.
// A running sprint that is late goes on past its end. What happened at or after
// closing is not part of the sprint.
func burndown(start, until time.Time, closed pgtype.Timestamptz, log []db.ListWorkSprintLogRow) []model.BurndownDay {
	out := []model.BurndownDay{}
	// Days that have not come yet are not reported.
	end := until.Truncate(24 * time.Hour)
	for day := start; !day.After(end) && len(out) < maxSprintDays; day = day.AddDate(0, 0, 1) {
		cut := day.AddDate(0, 0, 1)
		state := map[int64]db.ListWorkSprintLogRow{}
		for _, r := range log {
			if r.At.Time.Before(cut) && (!closed.Valid || r.At.Time.Before(closed.Time)) {
				state[r.TaskID] = r
			}
		}
		d := model.BurndownDay{Date: day.Format(time.DateOnly)}
		for _, r := range state {
			if !r.InScope {
				continue
			}
			d.TotalTasks++
			d.TotalPoints += int64(r.Points)
			if !r.Done {
				d.RemainingTasks++
				d.RemainingPoints += int64(r.Points)
			}
		}
		out = append(out, d)
	}
	return out
}

// Create opens a new planned sprint.
func (s *Sprints) Create(ctx context.Context, org, user int64, project uuid.UUID, in model.SprintInput) (model.Sprint, error) {
	p, err := s.tasks.projects.load(ctx, org, user, project, authz.CanManage)
	if err != nil {
		return model.Sprint{}, err
	}
	for field, v := range map[string]*string{"name": in.Name, "start_date": in.StartDate, "end_date": in.EndDate} {
		if v == nil {
			return model.Sprint{}, invalid(field, "required", field+" is required")
		}
	}
	var next db.WorkSprint
	if _, err := applySprint(&next, in); err != nil {
		return model.Sprint{}, err
	}
	err = s.tasks.write(ctx, org, p.ID, func(q *db.Queries, _ db.WorkProject) error {
		var err error
		next, err = q.CreateWorkSprint(ctx, db.CreateWorkSprintParams{
			OrganizationID: org, ProjectID: p.ID, Name: next.Name, Goal: next.Goal,
			StartDate: next.StartDate, EndDate: next.EndDate, CreatedBy: int8Of(user),
		})
		if err != nil {
			return err
		}
		return recordSprint(ctx, q, events.WorkSprintCreated, "created", org, user, next, map[string]any{})
	})
	if err != nil {
		return model.Sprint{}, err
	}
	return s.read(ctx, org, p.ID, next.ID)
}

// change runs fn on the sprint as it is once its project is locked.
func (s *Sprints) change(ctx context.Context, org, user int64, id uuid.UUID, fn func(q *db.Queries, p db.WorkProject, sp db.WorkSprint) error) (db.WorkSprint, error) {
	sp, err := s.load(ctx, org, user, id, authz.CanManage)
	if err != nil {
		return sp, err
	}
	err = s.tasks.write(ctx, org, sp.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		cur, err := getSprint(ctx, q, org, id)
		if err != nil {
			return err
		}
		sp = cur
		return fn(q, p, cur)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "uq_work_sprints_active" {
		err = model.ErrSprintActive
	}
	return sp, err
}

// Update changes a sprint that is not closed.
func (s *Sprints) Update(ctx context.Context, org, user int64, id uuid.UUID, in model.SprintInput) (model.Sprint, []string, error) {
	var changed []string
	sp, err := s.change(ctx, org, user, id, func(q *db.Queries, _ db.WorkProject, sp db.WorkSprint) error {
		if sp.Status == model.SprintClosed {
			return model.ErrSprintState
		}
		var err error
		if changed, err = applySprint(&sp, in); err != nil || len(changed) == 0 {
			return err
		}
		if err := q.UpdateWorkSprint(ctx, db.UpdateWorkSprintParams{
			OrganizationID: org, ID: sp.ID, Name: sp.Name, Goal: sp.Goal, StartDate: sp.StartDate, EndDate: sp.EndDate,
		}); err != nil {
			return err
		}
		return recordSprint(ctx, q, events.WorkSprintUpdated, "updated", org, user, sp, map[string]any{"changed_fields": changed})
	})
	if err != nil {
		return model.Sprint{}, nil, err
	}
	out, err := s.read(ctx, org, sp.ProjectID, sp.ID)
	return out, changed, err
}

// Delete removes a planned sprint; its tasks go back to the backlog.
func (s *Sprints) Delete(ctx context.Context, org, user int64, id uuid.UUID) error {
	_, err := s.change(ctx, org, user, id, func(q *db.Queries, _ db.WorkProject, sp db.WorkSprint) error {
		if sp.Status != model.SprintPlanned {
			return model.ErrSprintState
		}
		if err := q.ClearWorkSprintTasks(ctx, db.ClearWorkSprintTasksParams{OrganizationID: org, SprintID: int8Of(sp.ID)}); err != nil {
			return err
		}
		if err := q.DeleteWorkSprint(ctx, db.DeleteWorkSprintParams{OrganizationID: org, ID: sp.ID}); err != nil {
			return err
		}
		return recordSprint(ctx, q, events.WorkSprintDeleted, "deleted", org, user, sp, map[string]any{})
	})
	return err
}

// Start makes a planned sprint the active one.
func (s *Sprints) Start(ctx context.Context, org, user int64, id uuid.UUID) (model.Sprint, error) {
	sp, err := s.change(ctx, org, user, id, func(q *db.Queries, _ db.WorkProject, sp db.WorkSprint) error {
		if sp.Status != model.SprintPlanned {
			return model.ErrSprintState
		}
		if err := q.StartWorkSprint(ctx, db.StartWorkSprintParams{OrganizationID: org, ID: sp.ID}); err != nil {
			return err
		}
		return recordSprint(ctx, q, events.WorkSprintStarted, "started", org, user, sp, map[string]any{})
	})
	if err != nil {
		return model.Sprint{}, err
	}
	return s.read(ctx, org, sp.ProjectID, sp.ID)
}

// Close ends the active sprint and moves what is unfinished.
func (s *Sprints) Close(ctx context.Context, org, user int64, id uuid.UUID, in model.SprintCloseInput) (model.SprintCloseResult, error) {
	var out model.SprintCloseResult
	if in.ToBacklog && in.NextSprintUUID != nil {
		return out, invalid("to_backlog", "invalid", "give either next_sprint_uuid or to_backlog")
	}
	_, err := s.change(ctx, org, user, id, func(q *db.Queries, p db.WorkProject, sp db.WorkSprint) error {
		if sp.Status != model.SprintActive {
			return model.ErrSprintState
		}
		open, err := q.ListUnfinishedWorkSprintTasks(ctx, db.ListUnfinishedWorkSprintTasksParams{OrganizationID: org, SprintID: int8Of(sp.ID)})
		if err != nil {
			return err
		}
		var target pgtype.Int8
		var next *uuid.UUID
		switch {
		case in.NextSprintUUID != nil:
			t, err := openSprintOf(ctx, q, p, *in.NextSprintUUID, "next_sprint_uuid")
			if err != nil {
				return err
			}
			if t.ID == sp.ID {
				return invalid("next_sprint_uuid", "invalid", "that is the sprint being closed")
			}
			target, next = int8Of(t.ID), &t.Uuid
		case !in.ToBacklog && len(open) > 0:
			t, err := q.NextPlannedWorkSprint(ctx, db.NextPlannedWorkSprintParams{OrganizationID: org, ProjectID: p.ID, ExceptID: sp.ID})
			if errors.Is(err, pgx.ErrNoRows) {
				return model.ErrSprintNoNext
			}
			if err != nil {
				return err
			}
			target, next = int8Of(t.ID), &t.Uuid
		}
		if err := q.CloseWorkSprint(ctx, db.CloseWorkSprintParams{OrganizationID: org, ID: sp.ID}); err != nil {
			return err
		}
		ids := make([]int64, len(open))
		for i, t := range open {
			ids[i] = t.ID
		}
		if len(ids) > 0 {
			if err := q.SetWorkTaskSprint(ctx, db.SetWorkTaskSprintParams{OrganizationID: org, TaskIds: ids, SprintID: target}); err != nil {
				return err
			}
		}
		codes := make([]string, len(open))
		for i, t := range open {
			codes[i] = taskCode(p.Key, t.Number)
			if err := enqueueTask(ctx, q, events.WorkTaskUpdated, org, user, t.ID, t.Uuid, "sprint"); err != nil {
				return err
			}
		}
		out.Moved = len(open)
		if out.Moved > 0 {
			out.NextSprintUUID = next
		}
		return recordSprint(ctx, q, events.WorkSprintClosed, "closed", org, user, sp,
			map[string]any{"moved": codes, "to_backlog": out.Moved > 0 && next == nil})
	})
	return out, err
}

// openSprintOf is a sprint of the project that still takes tasks.
func openSprintOf(ctx context.Context, q *db.Queries, p db.WorkProject, id uuid.UUID, field string) (db.WorkSprint, error) {
	sp, err := getSprint(ctx, q, p.OrganizationID, id)
	if errors.Is(err, model.ErrSprintNotFound) || (err == nil && sp.ProjectID != p.ID) {
		return sp, invalid(field, "not_found", "no such sprint in this project")
	}
	if err == nil && sp.Status == model.SprintClosed {
		return sp, invalid(field, "closed", "the sprint is closed")
	}
	return sp, err
}

// SetTask puts a task into a sprint of its project, or takes it out.
func (s *Sprints) SetTask(ctx context.Context, org, user int64, task uuid.UUID, in model.TaskSprintInput) error {
	t, err := s.tasks.load(ctx, org, user, task, authz.CanEdit)
	if err != nil {
		return err
	}
	return s.tasks.write(ctx, org, t.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		cur, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: task})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrTaskNotFound
		}
		if err != nil {
			return err
		}
		var target pgtype.Int8
		if in.SprintUUID != nil {
			sp, err := openSprintOf(ctx, q, p, *in.SprintUUID, "sprint_uuid")
			if err != nil {
				return err
			}
			target = int8Of(sp.ID)
		}
		if target == cur.SprintID {
			return nil
		}
		if err := q.SetWorkTaskSprint(ctx, db.SetWorkTaskSprintParams{OrganizationID: org, TaskIds: []int64{cur.ID}, SprintID: target}); err != nil {
			return err
		}
		if err := enqueueTask(ctx, q, events.WorkTaskUpdated, org, user, cur.ID, cur.Uuid, "sprint"); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, taskAudit(user, "updated", cur.Uuid,
			map[string]any{"code": taskCode(p.Key, cur.Number), "changed_fields": []string{"sprint"}}))
	})
}

// applySprint writes the given fields into sp and returns which ones changed.
func applySprint(sp *db.WorkSprint, in model.SprintInput) ([]string, error) {
	var changed []string
	text := func(field string, v *string, dst *string, max int, required bool) error {
		if v == nil {
			return nil
		}
		next := strings.TrimSpace(*v)
		if required && next == "" {
			return invalid(field, "required", field+" is required")
		}
		if utf8.RuneCountInString(next) > max {
			return invalid(field, "too_long", fmt.Sprintf("at most %d characters", max))
		}
		if next != *dst {
			*dst, changed = next, append(changed, field)
		}
		return nil
	}
	day := func(field string, v *string, dst *pgtype.Date) error {
		if v == nil {
			return nil
		}
		next, err := time.Parse(time.DateOnly, *v)
		if err != nil || next.Year() < 2000 || next.Year() > 2100 {
			return invalid(field, "invalid", field+" is not a date")
		}
		if !dst.Valid || !dst.Time.Equal(next) {
			*dst, changed = pgtype.Date{Time: next, Valid: true}, append(changed, field)
		}
		return nil
	}
	if err := errors.Join(
		text("name", in.Name, &sp.Name, maxSprintName, true),
		text("goal", in.Goal, &sp.Goal, maxSprintGoal, false),
		day("start_date", in.StartDate, &sp.StartDate),
		day("end_date", in.EndDate, &sp.EndDate),
	); err != nil {
		var v *ValidationError
		if errors.As(err, &v) {
			return nil, v
		}
		return nil, err
	}
	if sp.EndDate.Time.Before(sp.StartDate.Time) {
		return nil, invalid("end_date", "before_start", "the end is before the start")
	}
	if sp.EndDate.Time.Sub(sp.StartDate.Time) >= maxSprintDays*24*time.Hour {
		return nil, invalid("end_date", "too_long", "a sprint is at most a year")
	}
	return changed, nil
}

// recordSprint writes the event and the audit record. Name and goal are free
// text and stay out of both.
func recordSprint(ctx context.Context, q *db.Queries, event, action string, org, user int64, sp db.WorkSprint, payload map[string]any) error {
	ev, err := events.NewDomain(event, org, events.WorkPayload{EntityUUID: sp.Uuid})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_sprint", &sp.ID, &sp.Uuid).WithActor(user)); err != nil {
		return err
	}
	return audit.Append(ctx, q, org, audit.Entry{
		Actor: audit.User(user), Action: model.SprintResource + "." + action, Resource: model.SprintResource,
		ResourceUUID: sp.Uuid, Payload: payload,
	})
}

func toSprint(r db.ListWorkSprintsRow) model.Sprint {
	sp := r.WorkSprint
	out := model.Sprint{
		UUID: sp.Uuid, Name: sp.Name, Goal: sp.Goal, Status: sp.Status,
		StartDate: sp.StartDate.Time.Format(time.DateOnly), EndDate: sp.EndDate.Time.Format(time.DateOnly),
		Tasks: r.Tasks, DoneTasks: r.DoneTasks, Points: r.Points, DonePoints: r.DonePoints,
	}
	if sp.ClosedAt.Valid {
		out.ClosedAt = &sp.ClosedAt.Time
	}
	return out
}
