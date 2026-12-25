package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Bulk changes many tasks of a project (TMS-26). Each one is a change of its
// own with the rules, the event and the record of Update, so some may fail
// while others go through. After an error the changes made so far are returned
// with it.
func (s *Tasks) Bulk(ctx context.Context, org, user int64, project uuid.UUID, in model.TaskBulkInput) ([]model.TaskBulkChange, []model.TaskBulkFailure, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanEdit)
	if errors.Is(err, model.ErrForbidden) {
		err = model.ErrTaskForbidden
	}
	if err != nil {
		return nil, nil, err
	}
	if p.ArchivedAt.Valid {
		return nil, nil, model.ErrArchived
	}
	if n := len(in.TaskUUIDs); n == 0 || n > model.MaxBulkTasks {
		return nil, nil, invalid("task_uuids", "invalid", fmt.Sprintf("1-%d tasks", model.MaxBulkTasks))
	}
	if in.StatusUUID == nil && in.PriorityUUID == nil && !in.AssigneeUUID.Set {
		return nil, nil, invalid("status_uuid", "required", "a status, a priority or an assignee is required")
	}
	seen := map[uuid.UUID]bool{}
	pending := make([]uuid.UUID, 0, len(in.TaskUUIDs))
	for _, id := range in.TaskUUIDs {
		if !seen[id] {
			seen[id], pending = true, append(pending, id)
		}
	}
	changed, failed := []model.TaskBulkChange{}, []model.TaskBulkFailure{}
	for {
		var blocked []model.TaskBulkFailure
		before := len(changed)
		for _, id := range pending {
			c, err := s.bulkItem(ctx, org, user, p.ID, id, in)
			var wait *model.BlockedError
			var bad *ValidationError
			switch {
			case err == nil:
				if len(c.Fields) > 0 {
					changed = append(changed, c)
				}
			case errors.As(err, &wait):
				blocked = append(blocked, model.TaskBulkFailure{UUID: id, Err: err})
			case errors.As(err, &bad) && bad.Field != "assignee_uuid":
				return changed, failed, err // no such status or priority: the same for every task
			case bad != nil, errors.Is(err, model.ErrTaskNotFound), errors.Is(err, model.ErrTaskChanged),
				errors.Is(err, model.ErrStoryPointsRequired), errors.Is(err, model.ErrTimeRequired):
				failed = append(failed, model.TaskBulkFailure{UUID: id, Err: err})
			default:
				return changed, failed, err
			}
		}
		// A task may have waited for another one of the selection that is
		// closed by now.
		if len(blocked) == 0 || len(changed) == before {
			return changed, append(failed, blocked...), nil
		}
		pending = pending[:0]
		for _, f := range blocked {
			pending = append(pending, f.UUID)
		}
	}
}

// bulkItem changes one task, whatever version it has now.
func (s *Tasks) bulkItem(ctx context.Context, org, user, project int64, id uuid.UUID, in model.TaskBulkInput) (model.TaskBulkChange, error) {
	t, err := s.projects.q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && t.ProjectID != project) {
		err = model.ErrTaskNotFound
	}
	if err != nil {
		return model.TaskBulkChange{}, err
	}
	out, fields, err := s.Update(ctx, org, user, id, model.TaskInput{
		Version: &t.Version, StatusUUID: in.StatusUUID, PriorityUUID: in.PriorityUUID, AssigneeUUID: in.AssigneeUUID, IgnoreBlockers: in.IgnoreBlockers,
	})
	return model.TaskBulkChange{UUID: id, Code: out.Code, Fields: fields}, err
}
