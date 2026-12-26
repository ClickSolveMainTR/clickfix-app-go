package usecase

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// taskAccess is what one person has on a task. An internal project is seen by
// everybody, so somebody may see the project and still need the dispatch to
// work on the task.
type taskAccess struct {
	// project: sees the project, and with it everything about the task.
	project bool
	// edit: may edit the project.
	edit bool
	// dispatched: the task is dispatched to a department of theirs (TMS-61).
	dispatched bool
}

// fullAccess is that of somebody who edits the project.
var fullAccess = taskAccess{project: true, edit: true}

// mayChange reports whether the person may change the fields of the input. A
// department the task is dispatched to moves it on and says who does it; the
// rest is up to the project.
func (a taskAccess) mayChange(in model.TaskInput) bool {
	return a.edit || a.dispatched && in.Title == nil && in.Description == nil && in.MentionUUIDs == nil && in.PriorityUUID == nil && in.LabelUUIDs == nil &&
		!in.ParentUUID.Set && !in.StartDate.Set && !in.DueDate.Set
}

// taskObjects are the objects that show a task: whoever may view one of them
// sees it.
func taskObjects(t db.WorkTask) []authz.Object {
	return []authz.Object{object(t.ProjectID), {Type: authz.TypeTask, ID: t.ID}}
}

// seesAny reports whether the person may view one of the objects.
func seesAny(ctx context.Context, check authz.Checker, org, user int64, objects ...authz.Object) (bool, error) {
	for _, o := range objects {
		if ok, err := check.Check(ctx, org, authz.User(user), authz.CanView, o); err != nil || ok {
			return ok && err == nil, err
		}
	}
	return false, nil
}

// open returns a task the user sees and what they have on it.
func (s *Tasks) open(ctx context.Context, org, user int64, id uuid.UUID) (db.WorkTask, taskAccess, error) {
	access := taskAccess{}
	t, err := s.projects.q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return t, access, model.ErrTaskNotFound
	}
	if err != nil {
		return t, access, err
	}
	for _, c := range []struct {
		dst      *bool
		relation string
		object   authz.Object
	}{
		{&access.project, authz.CanView, object(t.ProjectID)},
		{&access.edit, authz.CanEdit, object(t.ProjectID)},
		{&access.dispatched, authz.CanView, authz.Object{Type: authz.TypeTask, ID: t.ID}},
	} {
		if *c.dst, err = s.projects.check.Check(ctx, org, authz.User(user), c.relation, c.object); err != nil {
			return t, access, err
		}
	}
	if !access.project && !access.dispatched {
		return t, access, model.ErrTaskNotFound
	}
	return t, access, nil
}

// hideProject takes out what tells about other tasks of the project.
func hideProject(t *model.Task) { t.Parent, t.Subtasks, t.OpenBlockers = nil, 0, 0 }

// addDispatch fills in the dispatches and what the caller may do, and leaves
// out what they may not see.
func (s *Tasks) addDispatch(ctx context.Context, user int64, t db.WorkTask, p db.WorkProject, access taskAccess, out *model.TaskDetail) error {
	rows, err := s.projects.q.ListWorkTaskDispatches(ctx, db.ListWorkTaskDispatchesParams{OrganizationID: t.OrganizationID, TaskID: t.ID})
	if err != nil {
		return err
	}
	out.Dispatches, out.Statuses = make([]model.Dispatch, 0, len(rows)), []model.ConfigItem{}
	for _, r := range rows {
		out.Dispatches = append(out.Dispatches, model.Dispatch{
			Department: model.DepartmentRef{UUID: r.Uuid, Name: r.Name, Color: r.Color}, DispatchedAt: r.CreatedAt.Time,
		})
	}
	open, closed := !p.ArchivedAt.Valid, isClosed(*out.Status.Category)
	out.CanEdit = open && access.edit
	out.CanWork = open && (access.edit || access.dispatched && !closed)
	if out.CanEdit && !closed && p.Privacy != private {
		err := s.mayDispatch(ctx, t, user)
		if err != nil && !errors.Is(err, model.ErrDispatchForbidden) {
			return err
		}
		out.CanDispatch = err == nil
	}
	if access.project {
		return nil
	}
	hideProject(&out.Task)
	out.ViaDispatch, out.BlockedBy, out.Blocks = true, []model.TaskLink{}, []model.TaskLink{}
	if !out.CanWork {
		return nil
	}
	sets, items, err := effectiveSets(ctx, s.projects.q, p.OrganizationID, int8Of(p.OwnerDepartmentID), int8Of(p.ID))
	if err != nil {
		return err
	}
	for _, it := range itemsOf(sets, items, model.ConfigStatus) {
		out.Statuses = append(out.Statuses, model.ConfigItem{UUID: it.Uuid, Name: it.Name, Color: it.Color, Category: &it.Category.String})
	}
	return nil
}

func isClosed(category string) bool {
	return category == model.CategoryDone || category == model.CategoryCancelled
}

// mayDispatch is ErrDispatchForbidden unless the user may give access to a
// task of the project: they change it themselves and decide who is in the
// project, both for good, since a dispatch has no end date.
func (s *Tasks) mayDispatch(ctx context.Context, t db.WorkTask, user int64) error {
	for _, relation := range []string{authz.CanEdit, authz.CanManageMembers} {
		err := s.projects.hasUntil(ctx, t.OrganizationID, user, relation, object(t.ProjectID), time.Time{})
		if errors.Is(err, model.ErrForbidden) {
			return model.ErrDispatchForbidden
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Dispatch gives the task to another department (TMS-61): its members see and
// work on this one task until it is closed. The answer is false when the
// department had it already.
func (s *Tasks) Dispatch(ctx context.Context, org, user int64, id, department uuid.UUID) (model.TaskDetail, bool, error) {
	t, access, err := s.open(ctx, org, user, id)
	if err != nil {
		return model.TaskDetail{}, false, err
	}
	if err := s.mayDispatch(ctx, t, user); err != nil {
		return model.TaskDetail{}, false, err
	}
	return s.changeDispatch(ctx, org, user, t, access, department, "dispatched", func(q *db.Queries, p db.WorkProject, t db.WorkTask, d int64) (bool, []string, error) {
		if d == p.OwnerDepartmentID {
			return false, nil, invalid("department_uuid", "owner_department", "the project already belongs to this department")
		}
		if p.Privacy == private {
			return false, nil, model.ErrDispatchPrivate
		}
		category, err := q.WorkStatusCategory(ctx, db.WorkStatusCategoryParams{OrganizationID: org, ID: t.StatusID})
		if err != nil {
			return false, nil, err
		}
		if isClosed(category.String) {
			return false, nil, model.ErrDispatchClosed
		}
		n, err := q.DispatchWorkTask(ctx, db.DispatchWorkTaskParams{OrganizationID: org, TaskID: t.ID, DepartmentID: d, DispatchedBy: int8Of(user)})
		return n > 0, nil, err
	})
}

// Withdraw takes the task back from a department. An assignee who does not see
// the task any more is taken off it. The answer is false when the department
// did not have it.
func (s *Tasks) Withdraw(ctx context.Context, org, user int64, id, department uuid.UUID) (model.TaskDetail, bool, error) {
	t, access, err := s.open(ctx, org, user, id)
	if err != nil {
		return model.TaskDetail{}, false, err
	}
	members, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanManageMembers, object(t.ProjectID))
	if err == nil && (!access.edit || !members) {
		err = model.ErrDispatchForbidden
	}
	if err != nil {
		return model.TaskDetail{}, false, err
	}
	return s.changeDispatch(ctx, org, user, t, access, department, "dispatch_withdrawn", func(q *db.Queries, _ db.WorkProject, t db.WorkTask, d int64) (bool, []string, error) {
		n, err := q.WithdrawWorkTask(ctx, db.WithdrawWorkTaskParams{OrganizationID: org, TaskID: t.ID, DepartmentID: d, EndedBy: int8Of(user)})
		if err != nil || n == 0 || !t.AssigneeUserID.Valid {
			return n > 0, nil, err
		}
		held, err := authz.Holding(ctx, q, org, t.AssigneeUserID.Int64)
		if err != nil {
			return false, nil, err
		}
		if slices.ContainsFunc(taskObjects(t), func(o authz.Object) bool { return held.Has(authz.CanView, o) }) {
			return true, nil, nil
		}
		return true, []string{"assignee"}, q.UnassignWorkTask(ctx, db.UnassignWorkTaskParams{OrganizationID: org, ID: t.ID})
	})
}

// changeDispatch runs fn with the project locked and records what it did. fn
// returns whether anything changed and the other fields it changed.
func (s *Tasks) changeDispatch(ctx context.Context, org, user int64, t db.WorkTask, access taskAccess, department uuid.UUID, action string,
	fn func(q *db.Queries, p db.WorkProject, t db.WorkTask, department int64) (bool, []string, error),
) (model.TaskDetail, bool, error) {
	changed := false
	err := s.write(ctx, org, t.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		// It may have been deleted or closed before the lock.
		cur, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: t.Uuid})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrTaskNotFound
		}
		if err != nil {
			return err
		}
		d, err := q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: department})
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("department_uuid", "not_found", "department not found")
		}
		if err != nil {
			return err
		}
		done, fields, err := fn(q, p, cur, d.ID)
		if err != nil || !done {
			return err
		}
		changed = true
		if err := enqueueTask(ctx, q, events.WorkTaskUpdated, org, user, t.ID, t.Uuid, append([]string{"dispatches"}, fields...)...); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, taskAudit(user, action, t.Uuid, map[string]any{"code": taskCode(p.Key, t.Number), "department_uuid": department}))
	})
	if err != nil {
		return model.TaskDetail{}, false, err
	}
	out, err := s.detail(ctx, org, user, t, access)
	return out, changed, err
}

// Dispatched returns the open tasks dispatched to the departments of the user,
// newest first.
func (s *Tasks) Dispatched(ctx context.Context, org, user int64, limit, offset int32) ([]model.DispatchedTask, int64, error) {
	ids, err := s.projects.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeTask)
	if err != nil {
		return nil, 0, err
	}
	visible, err := s.projects.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return nil, 0, err
	}
	page, err := s.projects.q.PageDispatchedWorkTasks(ctx, db.PageDispatchedWorkTasksParams{OrganizationID: org, Ids: ids, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	byProject := map[int64][]int64{}
	for _, r := range page {
		byProject[r.ProjectID] = append(byProject[r.ProjectID], r.ID)
	}
	tasks := map[string]model.Task{}
	for project, of := range byProject {
		rows, err := s.read(ctx, db.ListWorkTasksParams{OrganizationID: org, ProjectID: project, Ids: of, LimitCount: limit})
		if err != nil {
			return nil, 0, err
		}
		for _, t := range rows {
			tasks[t.Code] = t
		}
	}
	out := make([]model.DispatchedTask, 0, len(page))
	for _, r := range page {
		t, ok := tasks[taskCode(r.ProjectKey, r.Number)]
		if !ok { // deleted meanwhile
			continue
		}
		if !slices.Contains(visible, r.ProjectID) {
			hideProject(&t)
		}
		out = append(out, model.DispatchedTask{Task: t, Project: model.ProjectRef{UUID: r.ProjectUuid, Key: r.ProjectKey, Name: r.ProjectName}})
	}
	return out, int64(len(ids)), nil
}
