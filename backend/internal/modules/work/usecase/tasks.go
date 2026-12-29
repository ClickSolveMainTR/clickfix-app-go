package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	maxTitle           = 300
	maxTaskDescription = 50000
	maxStoryPoints     = 999
)

// Tasks is the use case of tasks and subtasks (TMS-22). Whoever sees a project
// sees its tasks; whoever may edit it may change them. A department a task is
// dispatched to works on that task alone (TMS-61).
type Tasks struct {
	projects *Projects
	files    Files
}

// NewTasks builds the use case.
func NewTasks(projects *Projects) *Tasks { return &Tasks{projects: projects} }

// load returns the task when the user has the relation on it: CanView, or
// CanEdit for what only the project may do.
func (s *Tasks) load(ctx context.Context, org, user int64, id uuid.UUID, relation string) (db.WorkTask, error) {
	t, access, err := s.open(ctx, org, user, id)
	if err == nil && relation != authz.CanView && !access.edit {
		err = model.ErrTaskForbidden
	}
	return t, err
}

// List returns tasks of a project, newest first unless the filter sorts them.
func (s *Tasks) List(ctx context.Context, org, user int64, project uuid.UUID, f model.TaskFilter) ([]model.Task, int64, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return nil, 0, err
	}
	parent := pgtype.UUID{}
	if f.Parent != nil {
		parent = pgtype.UUID{Bytes: *f.Parent, Valid: true}
	}
	search, byAssignee := strings.TrimSpace(f.Q), f.Unassigned || len(f.Assignees) > 0
	out, err := s.read(ctx, db.ListWorkTasksParams{
		OrganizationID: org, ProjectID: p.ID, Search: search, Root: f.Root, Parent: parent, Statuses: f.Statuses, Priorities: f.Priorities,
		Labels: f.Labels, ByAssignee: byAssignee, Assignees: f.Assignees, Unassigned: f.Unassigned,
		SortField: f.Sort, SortDesc: f.SortDesc, LimitCount: f.Limit, OffsetCount: f.Offset,
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.projects.q.CountWorkTasks(ctx, db.CountWorkTasksParams{
		OrganizationID: org, ProjectID: p.ID, Search: search, Root: f.Root, Parent: parent, Statuses: f.Statuses, Priorities: f.Priorities,
		Labels: f.Labels, ByAssignee: byAssignee, Assignees: f.Assignees, Unassigned: f.Unassigned,
	})
	return out, total, err
}

func (s *Tasks) read(ctx context.Context, arg db.ListWorkTasksParams) ([]model.Task, error) {
	rows, err := s.projects.q.ListWorkTasks(ctx, arg)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	labels, err := s.projects.q.ListWorkTaskLabels(ctx, db.ListWorkTaskLabelsParams{OrganizationID: arg.OrganizationID, TaskIds: ids})
	if err != nil {
		return nil, err
	}
	out := make([]model.Task, 0, len(rows))
	for _, r := range rows {
		t := toTask(r)
		for _, l := range labels {
			if l.TaskID == r.ID {
				t.Labels = append(t.Labels, model.ConfigItem{UUID: l.Uuid, Name: l.Name, Color: l.Color})
			}
		}
		out = append(out, t)
	}
	return out, nil
}

func taskCode(key string, number int64) string { return fmt.Sprintf("%s-%d", key, number) }

func toTask(r db.ListWorkTasksRow) model.Task {
	day := func(d pgtype.Date) *string {
		if !d.Valid {
			return nil
		}
		v := d.Time.Format(time.DateOnly)
		return &v
	}
	t := model.Task{
		UUID: r.Uuid, Code: taskCode(r.ProjectKey, r.Number), Title: r.Title,
		Status:    model.ConfigItem{UUID: r.StatusUuid, Name: r.StatusName, Color: r.StatusColor, Category: &r.StatusCategory.String},
		Priority:  model.ConfigItem{UUID: r.PriorityUuid, Name: r.PriorityName, Color: r.PriorityColor, IsDefault: r.PriorityIsDefault},
		Labels:    []model.ConfigItem{},
		StartDate: day(r.StartDate), DueDate: day(r.DueDate), Subtasks: r.Subtasks, OpenBlockers: r.OpenBlockers, Version: r.Version,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.AssigneeUuid.Valid {
		t.Assignee = &model.UserRef{UUID: r.AssigneeUuid.Bytes, Name: r.AssigneeName.String, Surname: r.AssigneeSurname.String}
	}
	if r.StoryPoints.Valid {
		t.StoryPoints = &r.StoryPoints.Int16
	}
	if r.ParentUuid.Valid {
		t.Parent = &model.TaskRef{UUID: r.ParentUuid.Bytes, Code: taskCode(r.ProjectKey, r.ParentNumber.Int64), Title: r.ParentTitle.String}
	}
	return t
}

// Get returns one task.
func (s *Tasks) Get(ctx context.Context, org, user int64, id uuid.UUID) (model.TaskDetail, error) {
	t, access, err := s.open(ctx, org, user, id)
	if err != nil {
		return model.TaskDetail{}, err
	}
	return s.detail(ctx, org, user, t, access)
}

// detail shows the task with the access the caller had at the start of the
// request: closing a dispatched task ends it.
func (s *Tasks) detail(ctx context.Context, org, user int64, t db.WorkTask, access taskAccess) (model.TaskDetail, error) {
	rows, err := s.read(ctx, db.ListWorkTasksParams{OrganizationID: org, ProjectID: t.ProjectID, Ids: []int64{t.ID}, LimitCount: 1})
	if err != nil {
		return model.TaskDetail{}, err
	}
	if len(rows) == 0 { // deleted meanwhile
		return model.TaskDetail{}, model.ErrTaskNotFound
	}
	p, err := s.projects.q.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: t.ProjectID})
	if err != nil {
		return model.TaskDetail{}, err
	}
	out := model.TaskDetail{Task: rows[0], Description: t.Description, Project: model.ProjectRef{UUID: p.Uuid, Key: p.Key, Name: p.Name}}
	if out.Source, err = s.source(ctx, org, user, t.ID); err != nil {
		return model.TaskDetail{}, err
	}
	if out.BlockedBy, out.Blocks, err = dependencies(ctx, s.projects.q, p.Key, t); err != nil {
		return model.TaskDetail{}, err
	}
	mentions, err := s.projects.q.ListWorkTaskMentions(ctx, db.ListWorkTaskMentionsParams{OrganizationID: org, TaskID: t.ID})
	if err != nil {
		return model.TaskDetail{}, err
	}
	out.Mentions = make([]model.UserRef, 0, len(mentions))
	for _, m := range mentions {
		out.Mentions = append(out.Mentions, model.UserRef{UUID: m.Uuid, Name: m.Name, Surname: m.Surname})
	}
	return out, s.addDispatch(ctx, user, t, p, access, &out)
}

// Create opens a task, with ParentUUID below another one. Without a status it
// starts in the first todo status, without a priority it gets the default.
func (s *Tasks) Create(ctx context.Context, org, user int64, project uuid.UUID, in model.TaskInput) (model.TaskDetail, error) {
	return s.create(ctx, org, user, project, in, taskOrigin{})
}

// taskOrigin is what a new task is opened for, such as a request (TMS-51).
// lock runs before anything else is locked; save adds to the audit record.
type taskOrigin struct {
	lock func(q *db.Queries) error
	save func(q *db.Queries, task db.WorkTask, record map[string]any) error
}

func (s *Tasks) create(ctx context.Context, org, user int64, project uuid.UUID, in model.TaskInput, origin taskOrigin) (model.TaskDetail, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanEdit)
	if errors.Is(err, model.ErrForbidden) {
		err = model.ErrTaskForbidden
	}
	if err != nil {
		return model.TaskDetail{}, err
	}
	if in.Title == nil {
		return model.TaskDetail{}, invalid("title", "required", "title is required")
	}
	assignee, err := s.assignee(ctx, org, in.AssigneeUUID, object(p.ID))
	if err != nil {
		return model.TaskDetail{}, err
	}
	mentioned, err := s.mentions(ctx, db.WorkTask{OrganizationID: org, ProjectID: p.ID}, nil, in.MentionUUIDs)
	if err != nil {
		return model.TaskDetail{}, err
	}
	var source int64
	if in.SourceMessageUUID != nil {
		if source, err = s.sourceMessage(ctx, org, user, *in.SourceMessageUUID); err != nil {
			return model.TaskDetail{}, err
		}
	}
	var created db.WorkTask
	err = s.writeAfter(ctx, org, p.ID, origin.lock, func(q *db.Queries, cur db.WorkProject) error {
		next := db.WorkTask{OrganizationID: org, ProjectID: p.ID, AssigneeUserID: assignee}
		labels, _, err := applyTask(ctx, q, cur, &next, nil, in)
		if err != nil {
			return err
		}
		if cur.LabelRequired && len(labels) == 0 {
			return errLabelRequired()
		}
		if err := checkClosing(ctx, q, cur, nil, next); err != nil {
			return err
		}
		created, err = q.CreateWorkTask(ctx, db.CreateWorkTaskParams{
			OrganizationID: org, ProjectID: p.ID, ParentID: next.ParentID, Title: next.Title, Description: next.Description,
			StatusID: next.StatusID, PriorityID: next.PriorityID, AssigneeUserID: next.AssigneeUserID,
			StartDate: next.StartDate, DueDate: next.DueDate, StoryPoints: next.StoryPoints, CreatedBy: int8Of(user),
		})
		if err != nil {
			return err
		}
		if err := q.SetWorkTaskLabels(ctx, db.SetWorkTaskLabelsParams{OrganizationID: org, TaskID: created.ID, LabelIds: labels}); err != nil {
			return err
		}
		if err := q.SetWorkTaskMentions(ctx, db.SetWorkTaskMentionsParams{OrganizationID: org, TaskID: created.ID, UserIds: mentioned}); err != nil {
			return err
		}
		if err := enqueueLabeled(ctx, q, events.WorkTaskCreated, org, user, created, nil, mentioned); err != nil {
			return err
		}
		record := map[string]any{"code": taskCode(cur.Key, created.Number)}
		if source != 0 {
			if err := q.InsertWorkTaskSource(ctx, db.InsertWorkTaskSourceParams{OrganizationID: org, TaskID: created.ID, MessageID: source}); err != nil {
				return err
			}
			record["source_message_uuid"] = in.SourceMessageUUID.String()
		}
		if origin.save != nil {
			if err := origin.save(q, created, record); err != nil {
				return err
			}
		}
		return audit.Append(ctx, q, org, taskAudit(user, "created", created.Uuid, record))
	})
	if err != nil {
		return model.TaskDetail{}, err
	}
	return s.detail(ctx, org, user, created, fullAccess)
}

// Update changes a task and returns the changed fields.
func (s *Tasks) Update(ctx context.Context, org, user int64, id uuid.UUID, in model.TaskInput) (model.TaskDetail, []string, error) {
	t, access, err := s.open(ctx, org, user, id)
	if err != nil {
		return model.TaskDetail{}, nil, err
	}
	if !access.mayChange(in) {
		return model.TaskDetail{}, nil, model.ErrTaskForbidden
	}
	if in.SourceMessageUUID != nil {
		return model.TaskDetail{}, nil, invalid("source_message_uuid", "invalid", "set when the task is opened only")
	}
	if in.Version == nil {
		return model.TaskDetail{}, nil, invalid("version", "required", "version is required")
	}
	assignee, err := s.assignee(ctx, org, in.AssigneeUUID, taskObjects(t)...)
	if err != nil {
		return model.TaskDetail{}, nil, err
	}
	mentionsOf := db.ListWorkTaskMentionsParams{OrganizationID: org, TaskID: t.ID}
	var mentioned []int64
	if in.MentionUUIDs != nil {
		rows, err := s.projects.q.ListWorkTaskMentions(ctx, mentionsOf)
		if err != nil {
			return model.TaskDetail{}, nil, err
		}
		known := make(map[uuid.UUID]int64, len(rows))
		for _, m := range rows {
			known[m.Uuid] = m.UserID
		}
		if mentioned, err = s.mentions(ctx, t, known, in.MentionUUIDs); err != nil {
			return model.TaskDetail{}, nil, err
		}
	}
	var changed []string
	err = s.write(ctx, org, t.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		cur, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrTaskNotFound
		}
		if err != nil {
			return err
		}
		if cur.Version != *in.Version {
			return model.ErrTaskChanged
		}
		rows, err := q.ListWorkTaskLabels(ctx, db.ListWorkTaskLabelsParams{OrganizationID: org, TaskIds: []int64{cur.ID}})
		if err != nil {
			return err
		}
		old := make([]int64, 0, len(rows))
		for _, r := range rows {
			old = append(old, r.ID)
		}
		t = cur
		if in.AssigneeUUID.Set {
			t.AssigneeUserID = assignee
		}
		var labels []int64
		if labels, changed, err = applyTask(ctx, q, p, &t, old, in); err != nil {
			return err
		}
		if t.AssigneeUserID != cur.AssigneeUserID {
			changed = append(changed, "assignee")
		}
		var told []int64
		if in.MentionUUIDs != nil {
			was, err := q.ListWorkTaskMentions(ctx, mentionsOf)
			if err != nil {
				return err
			}
			for _, person := range mentioned {
				if !slices.ContainsFunc(was, func(m db.ListWorkTaskMentionsRow) bool { return m.UserID == person }) {
					told = append(told, person)
				}
			}
			if len(told) > 0 || len(mentioned) != len(was) {
				if err := q.SetWorkTaskMentions(ctx, db.SetWorkTaskMentionsParams{OrganizationID: org, TaskID: cur.ID, UserIds: mentioned}); err != nil {
					return err
				}
				changed = append(changed, "mentions")
			}
		}
		if len(changed) == 0 {
			return nil
		}
		if t.StatusID != cur.StatusID && !in.IgnoreBlockers {
			if err := checkBlockers(ctx, q, p.Key, t, cur.StatusID); err != nil {
				return err
			}
		}
		if slices.Contains(changed, "labels") {
			if p.LabelRequired && len(labels) == 0 {
				return errLabelRequired()
			}
			if err := q.SetWorkTaskLabels(ctx, db.SetWorkTaskLabelsParams{OrganizationID: org, TaskID: t.ID, LabelIds: labels}); err != nil {
				return err
			}
		}
		if err := checkClosing(ctx, q, p, &cur, t); err != nil {
			return err
		}
		if err := q.UpdateWorkTask(ctx, db.UpdateWorkTaskParams{
			OrganizationID: org, ID: t.ID, ParentID: t.ParentID, Title: t.Title, Description: t.Description, StatusID: t.StatusID,
			PriorityID: t.PriorityID, AssigneeUserID: t.AssigneeUserID, StartDate: t.StartDate, DueDate: t.DueDate, StoryPoints: t.StoryPoints,
		}); err != nil {
			return err
		}
		if err := enqueueLabeled(ctx, q, events.WorkTaskUpdated, org, user, t, old, told, changed...); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, taskAudit(user, "updated", t.Uuid, map[string]any{"code": taskCode(p.Key, t.Number), "changed_fields": changed}))
	})
	var blocked *model.BlockedError
	if errors.As(err, &blocked) && !access.project {
		err = &model.BlockedError{} // which tasks those are is not for them
	}
	if err != nil {
		return model.TaskDetail{}, nil, err
	}
	out, err := s.detail(ctx, org, user, t, access)
	return out, changed, err
}

// Delete removes a task and everything below it and returns how many tasks
// that were. The rows stay, so the codes are not given again.
func (s *Tasks) Delete(ctx context.Context, org, user int64, id uuid.UUID) (int, error) {
	t, err := s.load(ctx, org, user, id, authz.CanEdit)
	if err != nil {
		return 0, err
	}
	n := 0
	var files []db.Attachment
	err = s.write(ctx, org, t.ProjectID, func(q *db.Queries, _ db.WorkProject) error {
		rows, err := q.DeleteWorkTaskTree(ctx, db.DeleteWorkTaskTreeParams{OrganizationID: org, ProjectID: t.ProjectID, ID: t.ID})
		if err != nil {
			return err
		}
		if n = len(rows); n == 0 {
			return model.ErrTaskNotFound
		}
		ids, uuids := make([]int64, 0, n), make([]uuid.UUID, 0, n)
		for _, r := range rows {
			ids, uuids = append(ids, r.ID), append(uuids, r.Uuid)
		}
		if files, err = q.DeleteWorkTaskAttachments(ctx, db.DeleteWorkTaskAttachmentsParams{OrganizationID: org, TaskUuids: uuids}); err != nil {
			return err
		}
		if err := q.DeleteWorkTaskDrafts(ctx, db.DeleteWorkTaskDraftsParams{OrganizationID: org, TaskIds: ids}); err != nil {
			return err
		}
		timers, err := q.StopWorkTaskTimers(ctx, db.StopWorkTaskTimersParams{OrganizationID: org, TaskIds: ids})
		if err != nil {
			return err
		}
		for _, e := range timers {
			if err := enqueueTime(ctx, q, events.WorkTimeEntryUpdated, org, user, e.ID, e.Uuid); err != nil {
				return err
			}
		}
		if err := q.DropWorkTaskDependencies(ctx, db.DropWorkTaskDependenciesParams{OrganizationID: org, ProjectID: t.ProjectID, TaskIds: ids}); err != nil {
			return err
		}
		for _, r := range rows {
			if err := enqueueTask(ctx, q, events.WorkTaskDeleted, org, user, r.ID, r.Uuid); err != nil {
				return err
			}
		}
		return audit.Append(ctx, q, org, taskAudit(user, "deleted", id, map[string]any{"tasks": n}))
	})
	if err != nil {
		return 0, err
	}
	if len(files) > 0 {
		s.files.RemoveBytes(context.WithoutCancel(ctx), files...)
	}
	return n, nil
}

// write runs fn with the project locked and its sets held still, so that
// numbers, parents and items stay right until the end.
func (s *Tasks) write(ctx context.Context, org, project int64, fn func(q *db.Queries, p db.WorkProject) error) error {
	return s.writeAfter(ctx, org, project, nil, fn)
}

// writeAfter is write with something to lock before the project.
func (s *Tasks) writeAfter(ctx context.Context, org, project int64, lock func(q *db.Queries) error, fn func(q *db.Queries, p db.WorkProject) error) error {
	err := s.projects.withTx(ctx, func(q *db.Queries) error {
		if lock != nil {
			if err := lock(q); err != nil {
				return err
			}
		}
		if err := q.LockWorkConfigShared(ctx, org); err != nil {
			return err
		}
		p, err := lockOpen(ctx, q, org, project)
		if err != nil {
			return err
		}
		return fn(q, p)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "fk_work_tasks_assignee" { // left the organization meanwhile
		return errAssignee()
	}
	return err
}

// taskAudit is a record of the audit log (TMS-11). Titles and descriptions are
// free text and stay out of it.
func taskAudit(user int64, action string, task uuid.UUID, payload map[string]any) audit.Entry {
	return audit.Entry{
		Actor: audit.User(user), Action: model.TaskResource + "." + action, Resource: model.TaskResource,
		ResourceUUID: task, Payload: payload,
	}
}

func errLabelRequired() error {
	return invalid("label_uuids", "required", "tasks of this project need at least one label")
}

func errAssignee() error {
	return invalid("assignee_uuid", "no_access", "the person cannot see the task")
}

// assignee returns the internal id of the person to assign. They must be able
// to see the task, by one of the objects.
func (s *Tasks) assignee(ctx context.Context, org int64, in model.Optional[uuid.UUID], objects ...authz.Object) (pgtype.Int8, error) {
	if in.Value == nil {
		return pgtype.Int8{}, nil
	}
	id, err := s.projects.q.GetOrganizationMemberUserID(ctx, db.GetOrganizationMemberUserIDParams{OrganizationID: org, UserUuid: *in.Value})
	if errors.Is(err, pgx.ErrNoRows) {
		return pgtype.Int8{}, errAssignee()
	}
	if err != nil {
		return pgtype.Int8{}, err
	}
	ok, err := seesAny(ctx, s.projects.check, org, id, objects...)
	if err == nil && !ok {
		err = errAssignee()
	}
	return int8Of(id), err
}

// applyTask validates the input and writes it to t, except the assignee. It
// returns the labels the task has from now on and the changed fields. A new
// task has no id yet.
func applyTask(ctx context.Context, q *db.Queries, p db.WorkProject, t *db.WorkTask, labels []int64, in model.TaskInput) ([]int64, []string, error) {
	changed := []string{}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if n := utf8.RuneCountInString(title); n == 0 || n > maxTitle {
			return nil, nil, invalid("title", "invalid", fmt.Sprintf("1-%d characters", maxTitle))
		}
		if title != t.Title {
			t.Title, changed = title, append(changed, "title")
		}
	}
	if in.Description != nil && *in.Description != t.Description {
		if utf8.RuneCountInString(*in.Description) > maxTaskDescription {
			return nil, nil, invalid("description", "too_long", fmt.Sprintf("at most %d characters", maxTaskDescription))
		}
		t.Description, changed = *in.Description, append(changed, "description")
	}
	for _, d := range []struct {
		field string
		in    model.Optional[string]
		dst   *pgtype.Date
	}{{"start_date", in.StartDate, &t.StartDate}, {"due_date", in.DueDate, &t.DueDate}} {
		next, err := date(d.field, d.in.Value)
		if err != nil {
			return nil, nil, err
		}
		if d.in.Set && next != *d.dst {
			*d.dst, changed = next, append(changed, d.field)
		}
	}
	if in.StoryPoints.Set {
		next := pgtype.Int2{}
		if v := in.StoryPoints.Value; v != nil {
			if *v < 0 || *v > maxStoryPoints {
				return nil, nil, invalid("story_points", "invalid", fmt.Sprintf("0-%d", maxStoryPoints))
			}
			next = pgtype.Int2{Int16: int16(*v), Valid: true}
		}
		if next != t.StoryPoints {
			t.StoryPoints, changed = next, append(changed, "story_points")
		}
	}
	if t.StartDate.Valid && t.DueDate.Valid && t.DueDate.Time.Before(t.StartDate.Time) {
		return nil, nil, invalid("due_date", "before_start", "the due date is before the start date")
	}
	labels, items, err := applyItems(ctx, q, p, t, labels, in)
	if err != nil {
		return nil, nil, err
	}
	changed = append(changed, items...)
	if in.ParentUUID.Set {
		parent, err := findParent(ctx, q, *t, in.ParentUUID.Value)
		if err != nil {
			return nil, nil, err
		}
		if parent != t.ParentID {
			t.ParentID, changed = parent, append(changed, "parent")
		}
	}
	return labels, changed, nil
}

func date(field string, v *string) (pgtype.Date, error) {
	if v == nil {
		return pgtype.Date{}, nil
	}
	d, err := time.Parse(time.DateOnly, *v)
	if err != nil || d.Year() < 1 {
		return pgtype.Date{}, invalid(field, "invalid", "a day like 2026-12-24")
	}
	return pgtype.Date{Time: d, Valid: true}, nil
}

// applyItems sets the status, the priority and the labels. They come from the
// sets that count for the project.
func applyItems(ctx context.Context, q *db.Queries, p db.WorkProject, t *db.WorkTask, labels []int64, in model.TaskInput) ([]int64, []string, error) {
	changed := []string{}
	if t.ID != 0 && in.StatusUUID == nil && in.PriorityUUID == nil && in.LabelUUIDs == nil {
		return labels, changed, nil
	}
	sets, rows, err := effectiveSets(ctx, q, p.OrganizationID, int8Of(p.OwnerDepartmentID), int8Of(p.ID))
	if err != nil {
		return nil, nil, err
	}
	// pick finds the item; without an id it is the starting item of a new task.
	pick := func(kind string, id *uuid.UUID, start func(db.WorkConfigItem) bool, dst *int64) error {
		match := start
		if id != nil {
			match = func(it db.WorkConfigItem) bool { return it.Uuid == *id }
		} else if t.ID != 0 {
			return nil
		}
		items := itemsOf(sets, rows, kind)
		i := slices.IndexFunc(items, match)
		if i < 0 {
			return invalid(kind+"_uuid", "not_found", "the project does not have this "+kind)
		}
		if items[i].ID != *dst {
			*dst, changed = items[i].ID, append(changed, kind)
		}
		return nil
	}
	if err := pick(model.ConfigStatus, in.StatusUUID, func(it db.WorkConfigItem) bool { return it.Category.String == model.CategoryTodo }, &t.StatusID); err != nil {
		return nil, nil, err
	}
	if err := pick(model.ConfigPriority, in.PriorityUUID, func(it db.WorkConfigItem) bool { return it.IsDefault }, &t.PriorityID); err != nil {
		return nil, nil, err
	}
	if in.LabelUUIDs == nil {
		return labels, changed, nil
	}
	next := []int64{}
	items := itemsOf(sets, rows, model.ConfigLabel)
	for _, id := range *in.LabelUUIDs {
		i := slices.IndexFunc(items, func(it db.WorkConfigItem) bool { return it.Uuid == id })
		if i < 0 {
			return nil, nil, invalid("label_uuids", "not_found", "the project does not have this label")
		}
		next = append(next, items[i].ID)
	}
	slices.Sort(next)
	next = slices.Compact(next)
	if slices.Sort(labels); !slices.Equal(next, labels) {
		changed = append(changed, "labels")
	}
	return next, changed, nil
}

// checkClosing keeps a task from getting into the done category, or losing its
// estimate there, without what the project asks for (TMS-30, TMS-31). Tasks
// that were already done before the setting stay editable. old is nil for a
// new task.
func checkClosing(ctx context.Context, q *db.Queries, p db.WorkProject, old *db.WorkTask, next db.WorkTask) error {
	if old != nil && old.StatusID == next.StatusID && old.StoryPoints == next.StoryPoints {
		return nil
	}
	sets, rows, err := effectiveSets(ctx, q, p.OrganizationID, int8Of(p.OwnerDepartmentID), int8Of(p.ID))
	if err != nil {
		return err
	}
	statuses := itemsOf(sets, rows, model.ConfigStatus)
	done := func(id int64) bool {
		return slices.ContainsFunc(statuses, func(it db.WorkConfigItem) bool {
			return it.ID == id && it.Category.String == model.CategoryDone
		})
	}
	if !done(next.StatusID) {
		return nil
	}
	measure, err := q.WorkProjectEstimationMeasure(ctx, db.WorkProjectEstimationMeasureParams{OrganizationID: p.OrganizationID, ID: p.ID})
	if err != nil {
		return err
	}
	wasDone := old != nil && done(old.StatusID)
	switch measure {
	case model.MeasureStoryPoints:
		if !next.StoryPoints.Valid && (!wasDone || old.StoryPoints.Valid) {
			return model.ErrStoryPointsRequired
		}
	case model.MeasureTimeTracking:
		if wasDone {
			return nil
		}
		var n int64
		if old != nil {
			n, err = q.CountFinishedWorkTimeEntries(ctx, db.CountFinishedWorkTimeEntriesParams{OrganizationID: p.OrganizationID, TaskID: old.ID})
			if err != nil {
				return err
			}
		}
		if n == 0 {
			return model.ErrTimeRequired
		}
	}
	return nil
}

// findParent resolves the task to put t below: one of the same project that
// is not t itself or below it.
func findParent(ctx context.Context, q *db.Queries, t db.WorkTask, id *uuid.UUID) (pgtype.Int8, error) {
	if id == nil {
		return pgtype.Int8{}, nil
	}
	parent, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: t.OrganizationID, Uuid: *id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && parent.ProjectID != t.ProjectID) {
		return pgtype.Int8{}, invalid("parent_uuid", "not_found", "no such task in this project")
	}
	if err != nil {
		return pgtype.Int8{}, err
	}
	if t.ID != 0 {
		below, err := q.WorkTaskIsBelow(ctx, db.WorkTaskIsBelowParams{OrganizationID: t.OrganizationID, ID: parent.ID, Ancestor: t.ID})
		if err != nil {
			return pgtype.Int8{}, err
		}
		if below {
			return pgtype.Int8{}, invalid("parent_uuid", "cycle", "a task cannot go below itself")
		}
	}
	return int8Of(parent.ID), nil
}

// enqueueLabeled is enqueueTask for a task whose labels may have changed; old
// are those it had, and told are the people its description now mentions.
func enqueueLabeled(ctx context.Context, q *db.Queries, name string, org, user int64, t db.WorkTask, old, told []int64, changed ...string) error {
	added := []uuid.UUID{}
	if name == events.WorkTaskCreated || slices.Contains(changed, "labels") {
		rows, err := q.ListWorkTaskLabels(ctx, db.ListWorkTaskLabelsParams{OrganizationID: org, TaskIds: []int64{t.ID}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if !slices.Contains(old, r.ID) {
				added = append(added, r.Uuid)
			}
		}
	}
	return enqueueTaskPayload(ctx, q, name, org, user, t.ID, events.WorkPayload{EntityUUID: t.Uuid, ChangedFields: changed, AddedLabelUUIDs: added, MentionedUserIDs: told})
}

func enqueueTask(ctx context.Context, q *db.Queries, name string, org, user, id int64, uid uuid.UUID, changed ...string) error {
	return enqueueTaskPayload(ctx, q, name, org, user, id, events.WorkPayload{EntityUUID: uid, ChangedFields: changed})
}

func enqueueTaskPayload(ctx context.Context, q *db.Queries, name string, org, user, id int64, p events.WorkPayload) error {
	p.AutomationTrace = events.AutomationTrace(ctx)
	ev, err := events.NewDomain(name, org, p)
	if err != nil {
		return err
	}
	ev = ev.WithEntity("work_task", &id, &p.EntityUUID)
	if user > 0 { // 0: a git host delivery (TMS-55)
		ev = ev.WithActor(user)
	}
	return outbox.EnqueueQueries(ctx, q, ev)
}
