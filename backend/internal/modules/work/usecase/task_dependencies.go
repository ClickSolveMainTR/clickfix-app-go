package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Dependency is a change between two tasks, by their codes.
type Dependency struct{ Blocker, Blocked string }

// SetDependency makes the task block the other one or wait for it (TMS-23).
// Both are in one project. The returned dependency is nil when it was there
// already.
func (s *Tasks) SetDependency(ctx context.Context, org, user int64, id, other uuid.UUID, in model.DependencyInput) (model.TaskDetail, *Dependency, error) {
	if in.Type != model.DependencyBlocks && in.Type != model.DependencyBlockedBy {
		return model.TaskDetail{}, nil, invalid("type", "invalid", "blocks or blocked_by")
	}
	return s.changeDependency(ctx, org, user, id, other, "dependency_added", func(q *db.Queries, t, o db.WorkTask) (blocker, blocked db.WorkTask, done bool, err error) {
		blocker, blocked = o, t
		if in.Type == model.DependencyBlocks {
			blocker, blocked = t, o
		}
		circle, err := q.WorkTaskWaitsFor(ctx, db.WorkTaskWaitsForParams{OrganizationID: org, ProjectID: t.ProjectID, ID: blocker.ID, Other: blocked.ID})
		if err != nil {
			return blocker, blocked, false, err
		}
		if circle {
			return blocker, blocked, false, invalid("task_uuid", "cycle", "the tasks would wait for each other")
		}
		n, err := q.AddWorkTaskDependency(ctx, db.AddWorkTaskDependencyParams{OrganizationID: org, ProjectID: t.ProjectID, BlockedID: blocked.ID, BlockerID: blocker.ID})
		return blocker, blocked, n > 0, err
	})
}

// RemoveDependency ends the dependency between two tasks, whichever way it
// goes. The returned dependency is nil when there was none.
func (s *Tasks) RemoveDependency(ctx context.Context, org, user int64, id, other uuid.UUID) (model.TaskDetail, *Dependency, error) {
	return s.changeDependency(ctx, org, user, id, other, "dependency_removed", func(q *db.Queries, t, o db.WorkTask) (blocker, blocked db.WorkTask, done bool, err error) {
		blockedID, err := q.RemoveWorkTaskDependency(ctx, db.RemoveWorkTaskDependencyParams{OrganizationID: org, ProjectID: t.ProjectID, TaskID: t.ID, OtherID: o.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return t, o, false, nil
		}
		if blockedID == t.ID {
			return o, t, err == nil, err
		}
		return t, o, err == nil, err
	})
}

// changeDependency runs fn on both tasks with their project locked, so that
// two changes at once cannot close a circle, and records what it did.
func (s *Tasks) changeDependency(ctx context.Context, org, user int64, id, other uuid.UUID, action string,
	fn func(q *db.Queries, t, o db.WorkTask) (blocker, blocked db.WorkTask, done bool, err error),
) (model.TaskDetail, *Dependency, error) {
	t, err := s.load(ctx, org, user, id, authz.CanEdit)
	if err != nil {
		return model.TaskDetail{}, nil, err
	}
	var out *Dependency
	err = s.write(ctx, org, t.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		// Either may have been deleted before the lock.
		if t, err = q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: id}); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrTaskNotFound
		} else if err != nil {
			return err
		}
		o, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: other})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.ProjectID != t.ProjectID) {
			return invalid("task_uuid", "not_found", "no such task in this project")
		}
		if err != nil {
			return err
		}
		blocker, blocked, done, err := fn(q, t, o)
		if err != nil || !done {
			return err
		}
		if err := enqueueTask(ctx, q, events.WorkTaskUpdated, org, user, blocked.ID, blocked.Uuid, "blocked_by"); err != nil {
			return err
		}
		if err := enqueueTask(ctx, q, events.WorkTaskUpdated, org, user, blocker.ID, blocker.Uuid, "blocks"); err != nil {
			return err
		}
		out = &Dependency{Blocker: taskCode(p.Key, blocker.Number), Blocked: taskCode(p.Key, blocked.Number)}
		return audit.Append(ctx, q, org, taskAudit(user, action, id, map[string]any{"blocker": out.Blocker, "blocked": out.Blocked}))
	})
	if err != nil {
		return model.TaskDetail{}, nil, err
	}
	detail, err := s.detail(ctx, org, user, t, fullAccess)
	return detail, out, err
}

// dependencies returns the tasks the task waits for and those it blocks.
func dependencies(ctx context.Context, q *db.Queries, key string, t db.WorkTask) (blockedBy, blocks []model.TaskLink, err error) {
	rows, err := q.ListWorkTaskDependencies(ctx, db.ListWorkTaskDependenciesParams{OrganizationID: t.OrganizationID, ProjectID: t.ProjectID, TaskID: t.ID})
	if err != nil {
		return nil, nil, err
	}
	blockedBy, blocks = []model.TaskLink{}, []model.TaskLink{}
	for _, r := range rows {
		link := model.TaskLink{
			TaskRef: model.TaskRef{UUID: r.Uuid, Code: taskCode(key, r.Number), Title: r.Title},
			Status:  model.ConfigItem{UUID: r.StatusUuid, Name: r.StatusName, Color: r.StatusColor, Category: &r.StatusCategory.String},
		}
		if r.Blocks {
			blocks = append(blocks, link)
		} else {
			blockedBy = append(blockedBy, link)
		}
	}
	return blockedBy, blocks, nil
}

// checkBlockers answers a *model.BlockedError when t goes forward from the
// status it had while tasks it waits for are still open.
func checkBlockers(ctx context.Context, q *db.Queries, key string, t db.WorkTask, from int64) error {
	step := map[string]int{model.CategoryInProgress: 1, model.CategoryInReview: 2, model.CategoryDone: 3} // todo and cancelled: 0
	old, err := q.WorkStatusCategory(ctx, db.WorkStatusCategoryParams{OrganizationID: t.OrganizationID, ID: from})
	if err != nil {
		return err
	}
	next, err := q.WorkStatusCategory(ctx, db.WorkStatusCategoryParams{OrganizationID: t.OrganizationID, ID: t.StatusID})
	if err != nil || step[next.String] <= step[old.String] {
		return err
	}
	blockedBy, _, err := dependencies(ctx, q, key, t)
	if err != nil {
		return err
	}
	open := &model.BlockedError{}
	for _, b := range blockedBy {
		if c := *b.Status.Category; c != model.CategoryDone && c != model.CategoryCancelled {
			open.Tasks = append(open.Tasks, b.TaskRef)
		}
	}
	if len(open.Tasks) > 0 {
		return open
	}
	return nil
}
