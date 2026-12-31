package usecase

import (
	"context"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/safeconv"
	"github.com/jackc/pgx/v5/pgtype"
)

// Assigned returns the tasks assigned to the caller across the projects they
// see and the tasks dispatched to them (CF-289), the nearest due date first.
// A task whose project the caller does not see shows no more than a
// dispatched one does; a task they cannot see any more is left out.
func (s *Tasks) Assigned(ctx context.Context, org, user int64, f model.AssignedFilter) ([]model.DispatchedTask, int64, error) {
	categories := f.Categories
	if len(categories) == 0 {
		categories = model.OpenTaskCategories
	}
	visible, err := s.projects.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return nil, 0, err
	}
	dispatched, err := s.projects.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeTask)
	if err != nil {
		return nil, 0, err
	}
	project := pgtype.UUID{}
	if f.Project != nil {
		project = pgtype.UUID{Bytes: *f.Project, Valid: true}
	}
	assignee := pgtype.Int8{Int64: user, Valid: true}
	page, err := s.projects.q.PageAssignedWorkTasks(ctx, db.PageAssignedWorkTasksParams{
		OrganizationID: org, UserID: assignee, Projects: visible, Tasks: dispatched, Project: project, Categories: categories,
		LimitCount: f.Limit, OffsetCount: f.Offset,
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.projects.q.CountAssignedWorkTasks(ctx, db.CountAssignedWorkTasksParams{
		OrganizationID: org, UserID: assignee, Projects: visible, Tasks: dispatched, Project: project, Categories: categories,
	})
	if err != nil {
		return nil, 0, err
	}
	byProject := map[int64][]int64{}
	for _, r := range page {
		byProject[r.ProjectID] = append(byProject[r.ProjectID], r.ID)
	}
	tasks := map[string]model.Task{}
	for project, of := range byProject {
		rows, err := s.read(ctx, db.ListWorkTasksParams{OrganizationID: org, ProjectID: project, Ids: of, LimitCount: safeconv.ToInt32(len(of))})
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
	return out, total, nil
}
