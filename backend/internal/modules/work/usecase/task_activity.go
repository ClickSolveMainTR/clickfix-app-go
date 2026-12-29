package usecase

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
)

// Activity returns what happened to a task, newest first (TMS-29). It is read
// from the audit log, but only action, field names, person and time leave it,
// so whoever sees the task may read it. A department the task is dispatched to
// is not told about other tasks of the project.
func (s *Tasks) Activity(ctx context.Context, org, user int64, task uuid.UUID, limit, offset int32) ([]model.TaskActivity, int64, error) {
	t, access, err := s.open(ctx, org, user, task)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.projects.q.ListWorkTaskActivity(ctx, db.ListWorkTaskActivityParams{
		OrganizationID: org, TaskUuid: t.Uuid, ShowProject: access.project, LimitCount: limit, OffsetCount: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.TaskActivity, 0, len(rows))
	for _, r := range rows {
		a := model.TaskActivity{UUID: r.Uuid, Action: strings.TrimPrefix(r.Action, model.TaskResource+"."), Automated: r.Automated, CreatedAt: r.CreatedAt.Time}
		if err := json.Unmarshal(r.ChangedFields, &a.ChangedFields); err != nil {
			return nil, 0, err
		}
		if !access.project {
			a.ChangedFields = slices.DeleteFunc(a.ChangedFields, func(f string) bool { return f == "parent" })
		}
		if r.ActorUuid.Valid {
			a.Actor = &model.UserRef{UUID: r.ActorUuid.Bytes, Name: r.ActorName.String, Surname: r.ActorSurname.String}
		}
		out = append(out, a)
	}
	total, err := s.projects.q.CountWorkTaskActivity(ctx, db.CountWorkTaskActivityParams{OrganizationID: org, TaskUuid: t.Uuid, ShowProject: access.project})
	return out, total, err
}
