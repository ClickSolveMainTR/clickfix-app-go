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
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	maxMilestoneName        = 120
	maxMilestoneDescription = 1000
)

// Milestones is the use case of milestones (TMS-33). Whoever sees a project
// sees its milestones, whoever may edit it links tasks, a manager sets them up.
type Milestones struct {
	tasks *Tasks
}

// NewMilestones builds the use case.
func NewMilestones(tasks *Tasks) *Milestones { return &Milestones{tasks: tasks} }

func (s *Milestones) q() *db.Queries { return s.tasks.projects.q }

// List returns the milestones of a project.
func (s *Milestones) List(ctx context.Context, org, user int64, project uuid.UUID) (model.MilestoneList, error) {
	out := model.MilestoneList{Items: []model.Milestone{}, Unit: model.UnitTasks}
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
	rows, err := s.q().ListWorkMilestones(ctx, db.ListWorkMilestonesParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.Items = append(out.Items, toMilestone(r))
	}
	return out, nil
}

// load returns the milestone when the caller has the relation on its project.
func (s *Milestones) load(ctx context.Context, org, user int64, id uuid.UUID, relation string) (db.WorkMilestone, error) {
	m, err := getMilestone(ctx, s.q(), org, id)
	if err != nil {
		return m, err
	}
	err = s.tasks.projects.allow(ctx, org, user, m.ProjectID, relation)
	if errors.Is(err, model.ErrProjectNotFound) {
		err = model.ErrMilestoneNotFound
	}
	return m, err
}

func getMilestone(ctx context.Context, q *db.Queries, org int64, id uuid.UUID) (db.WorkMilestone, error) {
	m, err := q.GetWorkMilestone(ctx, db.GetWorkMilestoneParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrMilestoneNotFound
	}
	return m, err
}

func (s *Milestones) read(ctx context.Context, org, project, id int64) (model.Milestone, error) {
	rows, err := s.q().ListWorkMilestones(ctx, db.ListWorkMilestonesParams{OrganizationID: org, ProjectID: project, ID: int8Of(id)})
	if err != nil {
		return model.Milestone{}, err
	}
	if len(rows) == 0 {
		return model.Milestone{}, model.ErrMilestoneNotFound
	}
	return toMilestone(rows[0]), nil
}

// Get returns a milestone with its tasks.
func (s *Milestones) Get(ctx context.Context, org, user int64, id uuid.UUID) (model.MilestoneDetail, error) {
	out := model.MilestoneDetail{Tasks: []model.SprintTask{}}
	m, err := s.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return out, err
	}
	if out.Milestone, err = s.read(ctx, org, m.ProjectID, m.ID); err != nil {
		return out, err
	}
	p, err := s.q().GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: m.ProjectID})
	if err != nil {
		return out, err
	}
	tasks, err := s.q().ListWorkMilestoneTasks(ctx, db.ListWorkMilestoneTasksParams{OrganizationID: org, MilestoneID: int8Of(m.ID)})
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
	return out, nil
}

// Create adds a milestone to a project.
func (s *Milestones) Create(ctx context.Context, org, user int64, project uuid.UUID, in model.MilestoneInput) (model.Milestone, error) {
	p, err := s.tasks.projects.load(ctx, org, user, project, authz.CanManage)
	if err != nil {
		return model.Milestone{}, err
	}
	if in.Name == nil {
		return model.Milestone{}, invalid("name", "required", "name is required")
	}
	var next db.WorkMilestone
	if _, err := applyMilestone(&next, in); err != nil {
		return model.Milestone{}, err
	}
	err = s.tasks.write(ctx, org, p.ID, func(q *db.Queries, _ db.WorkProject) error {
		var err error
		next, err = q.CreateWorkMilestone(ctx, db.CreateWorkMilestoneParams{
			OrganizationID: org, ProjectID: p.ID, Name: next.Name, Description: next.Description,
			DueDate: next.DueDate, CreatedBy: int8Of(user),
		})
		if err != nil {
			return err
		}
		return recordMilestone(ctx, q, events.WorkMilestoneCreated, "created", org, user, next, map[string]any{})
	})
	if err != nil {
		return model.Milestone{}, err
	}
	return s.read(ctx, org, p.ID, next.ID)
}

// change runs fn on the milestone as it is once its project is locked.
func (s *Milestones) change(ctx context.Context, org, user int64, id uuid.UUID, fn func(q *db.Queries, m db.WorkMilestone) error) (db.WorkMilestone, error) {
	m, err := s.load(ctx, org, user, id, authz.CanManage)
	if err != nil {
		return m, err
	}
	err = s.tasks.write(ctx, org, m.ProjectID, func(q *db.Queries, _ db.WorkProject) error {
		cur, err := getMilestone(ctx, q, org, id)
		if err != nil {
			return err
		}
		m = cur
		return fn(q, cur)
	})
	return m, err
}

// Update changes a milestone.
func (s *Milestones) Update(ctx context.Context, org, user int64, id uuid.UUID, in model.MilestoneInput) (model.Milestone, []string, error) {
	var changed []string
	m, err := s.change(ctx, org, user, id, func(q *db.Queries, m db.WorkMilestone) error {
		var err error
		if changed, err = applyMilestone(&m, in); err != nil || len(changed) == 0 {
			return err
		}
		if err := q.UpdateWorkMilestone(ctx, db.UpdateWorkMilestoneParams{
			OrganizationID: org, ID: m.ID, Name: m.Name, Description: m.Description, DueDate: m.DueDate,
		}); err != nil {
			return err
		}
		return recordMilestone(ctx, q, events.WorkMilestoneUpdated, "updated", org, user, m, map[string]any{"changed_fields": changed})
	})
	if err != nil {
		return model.Milestone{}, nil, err
	}
	out, err := s.read(ctx, org, m.ProjectID, m.ID)
	return out, changed, err
}

// Delete removes a milestone; its tasks stay, unlinked.
func (s *Milestones) Delete(ctx context.Context, org, user int64, id uuid.UUID) error {
	_, err := s.change(ctx, org, user, id, func(q *db.Queries, m db.WorkMilestone) error {
		if err := q.ClearWorkMilestoneTasks(ctx, db.ClearWorkMilestoneTasksParams{OrganizationID: org, MilestoneID: int8Of(m.ID)}); err != nil {
			return err
		}
		if err := q.DeleteWorkMilestone(ctx, db.DeleteWorkMilestoneParams{OrganizationID: org, ID: m.ID}); err != nil {
			return err
		}
		return recordMilestone(ctx, q, events.WorkMilestoneDeleted, "deleted", org, user, m, map[string]any{})
	})
	return err
}

// SetTask links a task to a milestone of its project, or unlinks it.
func (s *Milestones) SetTask(ctx context.Context, org, user int64, task uuid.UUID, in model.TaskMilestoneInput) error {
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
		if in.MilestoneUUID != nil {
			m, err := getMilestone(ctx, q, org, *in.MilestoneUUID)
			if errors.Is(err, model.ErrMilestoneNotFound) || (err == nil && m.ProjectID != p.ID) {
				return invalid("milestone_uuid", "not_found", "no such milestone in this project")
			}
			if err != nil {
				return err
			}
			target = int8Of(m.ID)
		}
		if target == cur.MilestoneID {
			return nil
		}
		if err := q.SetWorkTaskMilestone(ctx, db.SetWorkTaskMilestoneParams{OrganizationID: org, ID: cur.ID, MilestoneID: target}); err != nil {
			return err
		}
		if err := enqueueTask(ctx, q, events.WorkTaskUpdated, org, user, cur.ID, cur.Uuid, "milestone"); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, taskAudit(user, "updated", cur.Uuid,
			map[string]any{"code": taskCode(p.Key, cur.Number), "changed_fields": []string{"milestone"}}))
	})
}

// applyMilestone writes the given fields into m and returns which ones changed.
func applyMilestone(m *db.WorkMilestone, in model.MilestoneInput) ([]string, error) {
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
	if err := text("name", in.Name, &m.Name, maxMilestoneName, true); err != nil {
		return nil, err
	}
	if err := text("description", in.Description, &m.Description, maxMilestoneDescription, false); err != nil {
		return nil, err
	}
	if in.DueDate != nil {
		var next pgtype.Date
		if *in.DueDate != "" {
			day, err := time.Parse(time.DateOnly, *in.DueDate)
			if err != nil || day.Year() < 2000 || day.Year() > 2100 {
				return nil, invalid("due_date", "invalid", "due_date is not a date")
			}
			next = pgtype.Date{Time: day, Valid: true}
		}
		if next.Valid != m.DueDate.Valid || !next.Time.Equal(m.DueDate.Time) {
			m.DueDate, changed = next, append(changed, "due_date")
		}
	}
	return changed, nil
}

// recordMilestone writes the event and the audit record. Name and description
// are free text and stay out of both.
func recordMilestone(ctx context.Context, q *db.Queries, event, action string, org, user int64, m db.WorkMilestone, payload map[string]any) error {
	ev, err := events.NewDomain(event, org, events.WorkPayload{EntityUUID: m.Uuid})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_milestone", &m.ID, &m.Uuid).WithActor(user)); err != nil {
		return err
	}
	return audit.Append(ctx, q, org, audit.Entry{
		Actor: audit.User(user), Action: model.MilestoneResource + "." + action, Resource: model.MilestoneResource,
		ResourceUUID: m.Uuid, Payload: payload,
	})
}

func toMilestone(r db.ListWorkMilestonesRow) model.Milestone {
	m := r.WorkMilestone
	out := model.Milestone{
		UUID: m.Uuid, Name: m.Name, Description: m.Description,
		Tasks: r.Tasks, DoneTasks: r.DoneTasks, Points: r.Points, DonePoints: r.DonePoints,
	}
	if m.DueDate.Valid {
		day := m.DueDate.Time.Format(time.DateOnly)
		out.DueDate = &day
	}
	return out
}
