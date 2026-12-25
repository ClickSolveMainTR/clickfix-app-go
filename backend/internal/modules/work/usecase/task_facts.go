package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// TaskFacts answers what notifications (TMS-18) and live channels (TMS-16)
// ask about a task.
type TaskFacts struct {
	Queries *db.Queries
	Checker authz.Checker
}

var _ notifications.TaskLookup = TaskFacts{}

func (f TaskFacts) find(ctx context.Context, org int64, task uuid.UUID) (db.WorkTask, bool, error) {
	t, err := f.Queries.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: task})
	if errors.Is(err, pgx.ErrNoRows) {
		return t, false, nil
	}
	return t, err == nil, err
}

// TaskProjectID implements live.TaskResolver.
func (f TaskFacts) TaskProjectID(ctx context.Context, org int64, task uuid.UUID) (int64, bool, error) {
	t, ok, err := f.find(ctx, org, task)
	return t.ProjectID, ok, err
}

// Task implements notifications.TaskLookup.
func (f TaskFacts) Task(ctx context.Context, org int64, task uuid.UUID) (notifications.TaskInfo, bool, error) {
	t, ok, err := f.find(ctx, org, task)
	if err != nil || !ok {
		return notifications.TaskInfo{}, false, err
	}
	p, err := f.Queries.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: t.ProjectID})
	if err != nil {
		return notifications.TaskInfo{}, false, err
	}
	rows, err := f.Queries.ListWorkTasks(ctx, db.ListWorkTasksParams{
		OrganizationID: org, ProjectID: t.ProjectID, ID: pgtype.Int8{Int64: t.ID, Valid: true}, LimitCount: 1,
	})
	if err != nil || len(rows) == 0 {
		return notifications.TaskInfo{}, false, err
	}
	out := notifications.TaskInfo{Title: t.Title, ProjectName: p.Name, Status: rows[0].StatusName, Private: p.Privacy == private}
	if t.AssigneeUserID.Valid {
		out.AssigneeUserID = &t.AssigneeUserID.Int64
	}
	return out, true, nil
}

// CanView implements notifications.TaskLookup.
func (f TaskFacts) CanView(ctx context.Context, org, user int64, task uuid.UUID) (bool, error) {
	t, ok, err := f.find(ctx, org, task)
	if err != nil || !ok {
		return false, err
	}
	return canView(ctx, f.Queries, f.Checker, org, user, t.ProjectID)
}

// Comment implements notifications.TaskLookup.
func (f TaskFacts) Comment(ctx context.Context, org int64, comment uuid.UUID) (string, bool, error) {
	c, err := f.Queries.GetWorkCommentByUUID(ctx, db.GetWorkCommentByUUIDParams{OrganizationID: org, Uuid: comment})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return c.Body, err == nil, err
}
