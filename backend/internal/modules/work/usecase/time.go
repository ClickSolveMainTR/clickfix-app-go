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
	maxTimeNote = 500
	// maxTimeEntry limits what is typed in; a forgotten timer may be longer
	// until it is corrected.
	maxTimeEntry = 24 * time.Hour
	// timeEntriesShown is how many entries of a task are returned.
	timeEntriesShown = 200
)

// Time is the use case of time tracking (TMS-31). Whoever sees a project sees
// its time; whoever may edit it logs their own; a manager corrects anyone's.
type Time struct {
	tasks *Tasks
	now   func() time.Time
}

// NewTime builds the use case.
func NewTime(tasks *Tasks) *Time { return &Time{tasks: tasks, now: time.Now} }

func (s *Time) clock() time.Time { return s.now().UTC().Truncate(time.Second) }

func (s *Time) q() *db.Queries { return s.tasks.projects.q }

func (s *Time) has(ctx context.Context, org, user, project int64, relation string) (bool, error) {
	return s.tasks.projects.check.Check(ctx, org, authz.User(user), relation, object(project))
}

// Task returns the time of one task.
func (s *Time) Task(ctx context.Context, org, user int64, id uuid.UUID) (model.TaskTime, error) {
	out := model.TaskTime{ByUser: []model.UserTime{}, Entries: []model.TimeEntry{}}
	t, err := s.tasks.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return out, err
	}
	p, err := s.q().GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: t.ProjectID})
	if err != nil {
		return out, err
	}
	var edit, manage bool
	if !p.ArchivedAt.Valid {
		if edit, err = s.has(ctx, org, user, p.ID, authz.CanEdit); err != nil {
			return out, err
		}
		if manage, err = s.has(ctx, org, user, p.ID, authz.CanManage); err != nil {
			return out, err
		}
	}
	out.CanLog = edit
	sums, err := s.q().SumWorkTimeByUser(ctx, db.SumWorkTimeByUserParams{OrganizationID: org, ProjectID: p.ID, TaskID: int8Of(t.ID)})
	if err != nil {
		return out, err
	}
	for _, r := range sums {
		out.TotalSeconds += r.Seconds
		out.ByUser = append(out.ByUser, model.UserTime{User: model.UserRef{UUID: r.UserUuid, Name: r.UserName, Surname: r.UserSurname}, Seconds: r.Seconds})
	}
	rows, err := s.q().ListWorkTimeEntries(ctx, db.ListWorkTimeEntriesParams{OrganizationID: org, TaskID: t.ID, LimitCount: timeEntriesShown})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		e := toTimeEntry(r)
		e.CanEdit = manage || (edit && r.UserID == user)
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}

// Project returns the totals of a project by person and by task.
func (s *Time) Project(ctx context.Context, org, user int64, id uuid.UUID) (model.ProjectTime, error) {
	out := model.ProjectTime{ByUser: []model.UserTime{}, ByTask: []model.TaskTimeTotal{}}
	p, err := s.tasks.projects.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return out, err
	}
	users, err := s.q().SumWorkTimeByUser(ctx, db.SumWorkTimeByUserParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return out, err
	}
	for _, r := range users {
		out.TotalSeconds += r.Seconds
		out.ByUser = append(out.ByUser, model.UserTime{User: model.UserRef{UUID: r.UserUuid, Name: r.UserName, Surname: r.UserSurname}, Seconds: r.Seconds})
	}
	tasks, err := s.q().SumWorkTimeByTask(ctx, db.SumWorkTimeByTaskParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return out, err
	}
	for _, r := range tasks {
		out.ByTask = append(out.ByTask, model.TaskTimeTotal{
			Task: model.TaskRef{UUID: r.TaskUuid, Code: taskCode(r.ProjectKey, r.TaskNumber), Title: r.TaskTitle}, Seconds: r.Seconds,
		})
	}
	return out, nil
}

// Running returns the running timer of the caller.
func (s *Time) Running(ctx context.Context, org, user int64) (model.Timer, error) {
	e, err := s.q().GetRunningWorkTimeEntry(ctx, db.GetRunningWorkTimeEntryParams{OrganizationID: org, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Timer{}, nil
	}
	if err != nil {
		return model.Timer{}, err
	}
	out, err := s.entry(ctx, org, user, e)
	if err != nil {
		return model.Timer{}, err
	}
	return model.Timer{Timer: &out}, nil
}

// entry reads one entry for the answer of its owner or editor. Somebody who
// lost access to the project does not learn what the task is called.
func (s *Time) entry(ctx context.Context, org, user int64, e db.WorkTimeEntry) (model.TimeEntry, error) {
	rows, err := s.q().ListWorkTimeEntries(ctx, db.ListWorkTimeEntriesParams{
		OrganizationID: org, TaskID: e.TaskID, ID: int8Of(e.ID), LimitCount: 1,
	})
	if err != nil {
		return model.TimeEntry{}, err
	}
	if len(rows) == 0 {
		return model.TimeEntry{}, model.ErrTimeNotFound
	}
	out := toTimeEntry(rows[0])
	view, err := s.has(ctx, org, user, e.ProjectID, authz.CanView)
	if err != nil {
		return model.TimeEntry{}, err
	}
	if !view {
		out.Task, out.Project = nil, nil
	}
	out.CanEdit = view
	return out, nil
}

// Start runs a timer on a task.
func (s *Time) Start(ctx context.Context, org, user int64, task uuid.UUID, in model.TimerInput) (model.TimeEntry, error) {
	t, err := s.tasks.load(ctx, org, user, task, authz.CanEdit)
	if err != nil {
		return model.TimeEntry{}, err
	}
	note, err := timeNote(in.Note)
	if err != nil {
		return model.TimeEntry{}, err
	}
	return s.create(ctx, org, user, t, task, db.CreateWorkTimeEntryParams{Note: note, StartedAt: stamp(s.clock())})
}

// Add saves time typed in by hand.
func (s *Time) Add(ctx context.Context, org, user int64, task uuid.UUID, in model.TimeInput) (model.TimeEntry, error) {
	t, err := s.tasks.load(ctx, org, user, task, authz.CanEdit)
	if err != nil {
		return model.TimeEntry{}, err
	}
	if in.StartedAt == nil {
		return model.TimeEntry{}, invalid("started_at", "required", "started_at is required")
	}
	if in.EndedAt == nil {
		return model.TimeEntry{}, invalid("ended_at", "required", "ended_at is required")
	}
	start, end := in.StartedAt.UTC().Truncate(time.Second), in.EndedAt.UTC().Truncate(time.Second)
	if err := s.checkRange(start, end); err != nil {
		return model.TimeEntry{}, err
	}
	note := ""
	if in.Note != nil {
		if note, err = timeNote(*in.Note); err != nil {
			return model.TimeEntry{}, err
		}
	}
	return s.create(ctx, org, user, t, task, db.CreateWorkTimeEntryParams{
		Note: note, StartedAt: stamp(start), EndedAt: stamp(end), Manual: true,
	})
}

func (s *Time) create(ctx context.Context, org, user int64, t db.WorkTask, id uuid.UUID, arg db.CreateWorkTimeEntryParams) (model.TimeEntry, error) {
	var created db.WorkTimeEntry
	err := s.tasks.write(ctx, org, t.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		cur, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrTaskNotFound
		}
		if err != nil {
			return err
		}
		if err := q.LockWorkTimeUser(ctx, db.LockWorkTimeUserParams{OrganizationID: org, UserID: user}); err != nil {
			return err
		}
		if !arg.EndedAt.Valid {
			_, err := q.GetRunningWorkTimeEntry(ctx, db.GetRunningWorkTimeEntryParams{OrganizationID: org, UserID: user})
			if err == nil {
				return model.ErrTimerRunning
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		end := arg.EndedAt.Time
		if !arg.EndedAt.Valid {
			end = s.clock()
		}
		if err := checkOverlap(ctx, q, org, user, 0, arg.StartedAt.Time, end); err != nil {
			return err
		}
		arg.OrganizationID, arg.ProjectID, arg.TaskID, arg.UserID = org, cur.ProjectID, cur.ID, user
		if created, err = q.CreateWorkTimeEntry(ctx, arg); err != nil {
			return err
		}
		return recordTime(ctx, q, events.WorkTimeEntryCreated, "created", org, user, created.ID, created.Uuid,
			map[string]any{"code": taskCode(p.Key, cur.Number), "manual": created.Manual})
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "uq_work_time_entries_running" {
		err = model.ErrTimerRunning
	}
	if err != nil {
		return model.TimeEntry{}, err
	}
	return s.entry(ctx, org, user, created)
}

// Stop ends the running timer of the caller. It works without access to the
// project and on an archived one, so that no timer is left running.
func (s *Time) Stop(ctx context.Context, org, user int64) (model.TimeEntry, error) {
	var stopped db.WorkTimeEntry
	err := s.tasks.projects.withTx(ctx, func(q *db.Queries) error {
		if err := q.LockWorkTimeUser(ctx, db.LockWorkTimeUserParams{OrganizationID: org, UserID: user}); err != nil {
			return err
		}
		e, err := q.GetRunningWorkTimeEntry(ctx, db.GetRunningWorkTimeEntryParams{OrganizationID: org, UserID: user})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrNoTimer
		}
		if err != nil {
			return err
		}
		end := s.clock()
		if end.Before(e.StartedAt.Time) {
			end = e.StartedAt.Time
		}
		e.EndedAt = stamp(end)
		if err := q.UpdateWorkTimeEntry(ctx, db.UpdateWorkTimeEntryParams{
			OrganizationID: org, ID: e.ID, StartedAt: e.StartedAt, EndedAt: e.EndedAt, Note: e.Note,
		}); err != nil {
			return err
		}
		stopped = e
		return recordTime(ctx, q, events.WorkTimeEntryUpdated, "updated", org, user, e.ID, e.Uuid,
			map[string]any{"changed_fields": []string{"ended_at"}})
	})
	if err != nil {
		return model.TimeEntry{}, err
	}
	return s.entry(ctx, org, user, stopped)
}

// editable returns the entry and its task when the caller may correct it.
func (s *Time) editable(ctx context.Context, org, user int64, id uuid.UUID) (db.WorkTimeEntry, error) {
	e, err := s.q().GetWorkTimeEntry(ctx, db.GetWorkTimeEntryParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return e, model.ErrTimeNotFound
	}
	if err != nil {
		return e, err
	}
	relation := authz.CanManage
	if e.UserID == user {
		relation = authz.CanEdit
	}
	err = s.tasks.projects.allow(ctx, org, user, e.ProjectID, relation)
	switch {
	case errors.Is(err, model.ErrProjectNotFound):
		err = model.ErrTimeNotFound
	case errors.Is(err, model.ErrForbidden):
		err = model.ErrTimeForbidden
	}
	return e, err
}

// Update corrects an entry. Setting ended_at on a running timer stops it.
func (s *Time) Update(ctx context.Context, org, user int64, id uuid.UUID, in model.TimeInput) (model.TimeEntry, []string, error) {
	e, err := s.editable(ctx, org, user, id)
	if err != nil {
		return model.TimeEntry{}, nil, err
	}
	var changed []string
	err = s.tasks.write(ctx, org, e.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		if err := q.LockWorkTimeUser(ctx, db.LockWorkTimeUserParams{OrganizationID: org, UserID: e.UserID}); err != nil {
			return err
		}
		cur, err := q.GetWorkTimeEntry(ctx, db.GetWorkTimeEntryParams{OrganizationID: org, Uuid: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrTimeNotFound
		}
		if err != nil {
			return err
		}
		next := cur
		if in.StartedAt != nil {
			if v := in.StartedAt.UTC().Truncate(time.Second); !v.Equal(cur.StartedAt.Time) {
				next.StartedAt, changed = stamp(v), append(changed, "started_at")
			}
		}
		if in.EndedAt != nil {
			if v := in.EndedAt.UTC().Truncate(time.Second); !cur.EndedAt.Valid || !v.Equal(cur.EndedAt.Time) {
				next.EndedAt, changed = stamp(v), append(changed, "ended_at")
			}
		}
		if in.Note != nil {
			note, err := timeNote(*in.Note)
			if err != nil {
				return err
			}
			if note != cur.Note {
				next.Note, changed = note, append(changed, "note")
			}
		}
		if len(changed) == 0 {
			e = cur
			return nil
		}
		if !next.StartedAt.Time.Equal(cur.StartedAt.Time) || next.EndedAt != cur.EndedAt {
			end := next.EndedAt.Time
			if next.EndedAt.Valid {
				err = s.checkRange(next.StartedAt.Time, end)
			} else if end = s.clock(); next.StartedAt.Time.After(end) {
				err = invalid("started_at", "future", "the time is in the future")
			}
			if err != nil {
				return err
			}
			if err := checkOverlap(ctx, q, org, cur.UserID, cur.ID, next.StartedAt.Time, end); err != nil {
				return err
			}
		}
		if err := q.UpdateWorkTimeEntry(ctx, db.UpdateWorkTimeEntryParams{
			OrganizationID: org, ID: next.ID, StartedAt: next.StartedAt, EndedAt: next.EndedAt, Note: next.Note,
		}); err != nil {
			return err
		}
		e = next
		return recordTime(ctx, q, events.WorkTimeEntryUpdated, "updated", org, user, e.ID, e.Uuid,
			map[string]any{"changed_fields": changed})
	})
	if err != nil {
		return model.TimeEntry{}, nil, err
	}
	out, err := s.entry(ctx, org, user, e)
	return out, changed, err
}

// Delete removes an entry. The last one of a finished task that asks for time
// stays (TMS-30).
func (s *Time) Delete(ctx context.Context, org, user int64, id uuid.UUID) error {
	e, err := s.editable(ctx, org, user, id)
	if err != nil {
		return err
	}
	return s.tasks.write(ctx, org, e.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		cur, err := q.GetWorkTimeEntry(ctx, db.GetWorkTimeEntryParams{OrganizationID: org, Uuid: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrTimeNotFound
		}
		if err != nil {
			return err
		}
		if cur.EndedAt.Valid {
			if err := checkKeepsTime(ctx, q, p, cur.TaskID); err != nil {
				return err
			}
		}
		if _, err := q.DeleteWorkTimeEntry(ctx, db.DeleteWorkTimeEntryParams{OrganizationID: org, ID: cur.ID}); err != nil {
			return err
		}
		return recordTime(ctx, q, events.WorkTimeEntryDeleted, "deleted", org, user, cur.ID, cur.Uuid, map[string]any{})
	})
}

// checkKeepsTime rejects removing the only finished entry of a done task of a
// project that asks for time.
func checkKeepsTime(ctx context.Context, q *db.Queries, p db.WorkProject, task int64) error {
	measure, err := q.WorkProjectEstimationMeasure(ctx, db.WorkProjectEstimationMeasureParams{OrganizationID: p.OrganizationID, ID: p.ID})
	if err != nil || measure != model.MeasureTimeTracking {
		return err
	}
	n, err := q.CountFinishedWorkTimeEntries(ctx, db.CountFinishedWorkTimeEntriesParams{OrganizationID: p.OrganizationID, TaskID: task})
	if err != nil || n > 1 {
		return err
	}
	done, err := q.WorkTaskIsDone(ctx, db.WorkTaskIsDoneParams{OrganizationID: p.OrganizationID, ID: task})
	if err == nil && done {
		err = model.ErrTimeRequired
	}
	return err
}

func (s *Time) checkRange(start, end time.Time) error {
	switch {
	case !end.After(start):
		return invalid("ended_at", "before_start", "the end is not after the start")
	case end.Sub(start) > maxTimeEntry:
		return invalid("ended_at", "too_long", "one entry is at most 24 hours")
	case end.After(s.clock().Add(time.Minute)):
		return invalid("ended_at", "future", "the time is in the future")
	case start.Year() < 2000:
		return invalid("started_at", "invalid", "the date is too old")
	}
	return nil
}

func checkOverlap(ctx context.Context, q *db.Queries, org, user, except int64, start, end time.Time) error {
	taken, err := q.WorkTimeOverlaps(ctx, db.WorkTimeOverlapsParams{
		OrganizationID: org, UserID: user, ExceptID: except, StartedAt: stamp(start), EndedAt: stamp(end),
	})
	if err == nil && taken {
		err = model.ErrTimeOverlap
	}
	return err
}

func stamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func timeNote(v string) (string, error) {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > maxTimeNote {
		return "", invalid("note", "too_long", fmt.Sprintf("at most %d characters", maxTimeNote))
	}
	return v, nil
}

// recordTime writes the event and the audit record. The note is free text and
// stays out of both.
func recordTime(ctx context.Context, q *db.Queries, event, action string, org, user, id int64, uid uuid.UUID, payload map[string]any) error {
	if err := enqueueTime(ctx, q, event, org, user, id, uid); err != nil {
		return err
	}
	return audit.Append(ctx, q, org, audit.Entry{
		Actor: audit.User(user), Action: model.TimeResource + "." + action, Resource: model.TimeResource,
		ResourceUUID: uid, Payload: payload,
	})
}

func enqueueTime(ctx context.Context, q *db.Queries, name string, org, user, id int64, uid uuid.UUID) error {
	ev, err := events.NewDomain(name, org, events.WorkPayload{EntityUUID: uid})
	if err != nil {
		return err
	}
	return outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_time_entry", &id, &uid).WithActor(user))
}

func toTimeEntry(r db.ListWorkTimeEntriesRow) model.TimeEntry {
	e := model.TimeEntry{
		UUID:      r.Uuid,
		User:      model.UserRef{UUID: r.UserUuid, Name: r.UserName, Surname: r.UserSurname},
		Task:      &model.TaskRef{UUID: r.TaskUuid, Code: taskCode(r.ProjectKey, r.TaskNumber), Title: r.TaskTitle},
		Project:   &model.ProjectRef{UUID: r.ProjectUuid, Key: r.ProjectKey, Name: r.ProjectName},
		StartedAt: r.StartedAt.Time, Note: r.Note, Manual: r.Manual,
	}
	if r.EndedAt.Valid {
		end := r.EndedAt.Time
		seconds := int64(end.Sub(r.StartedAt.Time) / time.Second)
		e.EndedAt, e.Seconds = &end, &seconds
	}
	return e
}
