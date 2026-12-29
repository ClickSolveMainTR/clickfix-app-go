package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	maxViewName   = 60
	maxViewSearch = 200
)

// Views returns the shared views of a project and the caller's own.
func (s *Tasks) Views(ctx context.Context, org, user int64, project uuid.UUID) ([]model.TaskView, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return nil, err
	}
	rows, err := s.projects.q.ListWorkTaskViews(ctx, db.ListWorkTaskViewsParams{OrganizationID: org, ProjectID: p.ID, UserID: user})
	if err != nil {
		return nil, err
	}
	err = s.mayShare(ctx, org, user, p)
	if err != nil && !errors.Is(err, model.ErrForbidden) && !errors.Is(err, model.ErrArchived) {
		return nil, err
	}
	out := make([]model.TaskView, 0, len(rows))
	for _, r := range rows {
		v, bad := toView(r, err == nil)
		if bad != nil {
			return nil, bad
		}
		out = append(out, v)
	}
	return out, nil
}

// CreateView saves a view: a personal one for whoever sees the project, a
// shared one for whoever may change its settings.
func (s *Tasks) CreateView(ctx context.Context, org, user int64, project uuid.UUID, in model.TaskViewInput) (model.TaskView, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return model.TaskView{}, err
	}
	if in.Name == nil {
		return model.TaskView{}, invalid("name", "required", "name is required")
	}
	if in.Filters == nil {
		return model.TaskView{}, invalid("filters", "required", "filters are required")
	}
	next := db.WorkTaskView{OwnerUserID: int8Of(user)}
	if in.Shared {
		if err := s.mayShare(ctx, org, user, p); err != nil {
			return model.TaskView{}, err
		}
		next.OwnerUserID = pgtype.Int8{}
	}
	if err := applyView(&next, in); err != nil {
		return model.TaskView{}, err
	}
	return s.changeView(ctx, org, user, p, in.Shared, "task_view_created", func(q *db.Queries) (db.WorkTaskView, error) {
		return q.CreateWorkTaskView(ctx, db.CreateWorkTaskViewParams{
			OrganizationID: org, ProjectID: p.ID, OwnerUserID: next.OwnerUserID, Name: next.Name, Filters: next.Filters,
		})
	})
}

// UpdateView changes the name or the filters of a view.
func (s *Tasks) UpdateView(ctx context.Context, org, user int64, project, id uuid.UUID, in model.TaskViewInput) (model.TaskView, error) {
	p, v, err := s.editableView(ctx, org, user, project, id)
	if err != nil {
		return model.TaskView{}, err
	}
	if err := applyView(&v, in); err != nil {
		return model.TaskView{}, err
	}
	return s.changeView(ctx, org, user, p, !v.OwnerUserID.Valid, "task_view_updated", func(q *db.Queries) (db.WorkTaskView, error) {
		out, err := q.UpdateWorkTaskView(ctx, db.UpdateWorkTaskViewParams{OrganizationID: org, ID: v.ID, Name: v.Name, Filters: v.Filters})
		if errors.Is(err, pgx.ErrNoRows) { // deleted meanwhile
			err = model.ErrViewNotFound
		}
		return out, err
	})
}

// DeleteView deletes a view and reports whether it was a shared one.
func (s *Tasks) DeleteView(ctx context.Context, org, user int64, project, id uuid.UUID) (bool, error) {
	p, v, err := s.editableView(ctx, org, user, project, id)
	if err != nil {
		return false, err
	}
	out, err := s.changeView(ctx, org, user, p, !v.OwnerUserID.Valid, "task_view_deleted", func(q *db.Queries) (db.WorkTaskView, error) {
		n, err := q.DeleteWorkTaskView(ctx, db.DeleteWorkTaskViewParams{OrganizationID: org, ID: v.ID})
		if err == nil && n == 0 {
			err = model.ErrViewNotFound
		}
		return v, err
	})
	return out.Shared, err
}

// changeView runs fn. A shared view belongs to the project, so its change is
// one of the project: with an event and a record. A personal one is nobody
// else's business.
func (s *Tasks) changeView(ctx context.Context, org, user int64, p db.WorkProject, shared bool, action string, fn func(q *db.Queries) (db.WorkTaskView, error)) (model.TaskView, error) {
	var row db.WorkTaskView
	err := s.projects.withTx(ctx, func(q *db.Queries) error {
		if shared {
			if _, err := lockOpen(ctx, q, org, p.ID); err != nil {
				return err
			}
		}
		var err error
		if row, err = fn(q); err != nil || !shared {
			return err
		}
		if err := enqueue(ctx, q, events.WorkProjectUpdated, org, user, p, "task_views"); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, projectAudit(user, action, p.Uuid, map[string]any{"view_uuid": row.Uuid}))
	})
	if err != nil {
		return model.TaskView{}, err
	}
	return toView(row, true)
}

// mayShare is nil when the user may change the shared views of the project.
func (s *Tasks) mayShare(ctx context.Context, org, user int64, p db.WorkProject) error {
	if p.ArchivedAt.Valid {
		return model.ErrArchived
	}
	return s.projects.allow(ctx, org, user, p.ID, authz.CanEditSettings)
}

func (s *Tasks) editableView(ctx context.Context, org, user int64, project, id uuid.UUID) (db.WorkProject, db.WorkTaskView, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return p, db.WorkTaskView{}, err
	}
	v, err := s.projects.q.GetWorkTaskView(ctx, db.GetWorkTaskViewParams{OrganizationID: org, ProjectID: p.ID, Uuid: id, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, v, model.ErrViewNotFound
	}
	if err == nil && !v.OwnerUserID.Valid {
		err = s.mayShare(ctx, org, user, p)
	}
	return p, v, err
}

func toView(r db.WorkTaskView, mayShare bool) (model.TaskView, error) {
	v := model.TaskView{UUID: r.Uuid, Name: r.Name, Shared: !r.OwnerUserID.Valid, UpdatedAt: r.UpdatedAt.Time}
	v.CanEdit = !v.Shared || mayShare
	return v, json.Unmarshal(r.Filters, &v.Filters)
}

// applyView validates the input and writes it to v.
func applyView(v *db.WorkTaskView, in model.TaskViewInput) error {
	if in.Name != nil {
		v.Name = strings.TrimSpace(*in.Name)
		if n := utf8.RuneCountInString(v.Name); n == 0 || n > maxViewName {
			return invalid("name", "invalid", fmt.Sprintf("1-%d characters", maxViewName))
		}
	}
	if in.Filters == nil {
		return nil
	}
	f := *in.Filters
	f.Q = strings.TrimSpace(f.Q)
	if utf8.RuneCountInString(f.Q) > maxViewSearch {
		return invalid("filters.q", "too_long", fmt.Sprintf("at most %d characters", maxViewSearch))
	}
	if max(len(f.Status), len(f.Priority), len(f.Label), len(f.Assignee)) > model.MaxTaskFilterValues {
		return invalid("filters", "too_many", fmt.Sprintf("at most %d values in a filter", model.MaxTaskFilterValues))
	}
	for _, a := range f.Assignee {
		if a == model.AssigneeMe || a == model.AssigneeNone {
			continue
		}
		if _, err := uuid.Parse(a); err != nil {
			return invalid("filters.assignee", "invalid", "me, none or the uuid of a person")
		}
	}
	if f.Sort != "" && !slices.Contains(model.TaskSorts, strings.TrimPrefix(f.Sort, "-")) {
		return invalid("filters.sort", "unknown", "sort by one of "+strings.Join(model.TaskSorts, ", "))
	}
	raw, err := json.Marshal(f)
	v.Filters = raw
	return err
}
