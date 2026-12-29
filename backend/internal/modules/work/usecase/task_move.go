package usecase

import (
	"context"
	"slices"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/jackc/pgx/v5/pgtype"
)

// itemsOf returns the items of the set of one kind, in order.
func itemsOf(sets []db.WorkConfigSet, rows []db.WorkConfigItem, kind string) []db.WorkConfigItem {
	i := slices.IndexFunc(sets, func(s db.WorkConfigSet) bool { return s.Kind == kind })
	if i < 0 {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r db.WorkConfigItem) bool { return r.SetID != sets[i].ID })
}

// closingError names what the tasks of the project miss to be closed.
func closingError(ctx context.Context, q *db.Queries, org, project int64) error {
	measure, err := q.WorkProjectEstimationMeasure(ctx, db.WorkProjectEstimationMeasureParams{OrganizationID: org, ID: project})
	if err != nil {
		return err
	}
	if measure == model.MeasureTimeTracking {
		return model.ErrTimeRequired
	}
	return model.ErrStoryPointsRequired
}

// moveProjectTasks gives the tasks of a project the items of its new owner
// department. Kinds the project has its own set of stay as they are.
func moveProjectTasks(ctx context.Context, q *db.Queries, p db.WorkProject, replacements []model.Replacement) error {
	sets, rows, err := effectiveSets(ctx, q, p.OrganizationID, int8Of(p.OwnerDepartmentID), int8Of(p.ID))
	if err != nil {
		return err
	}
	for _, kind := range configKinds {
		if err := moveTasks(ctx, q, p.OrganizationID, kind, []int64{p.ID}, itemsOf(sets, rows, kind), replacements); err != nil {
			return err
		}
	}
	return nil
}

// moveScopeTasks gives the tasks that follow the set of a scope the items that
// count from now on.
func moveScopeTasks(ctx context.Context, q *db.Queries, scope configScope, kind string, items []db.WorkConfigItem, replacements []model.Replacement) error {
	projects := []int64{scope.project.Int64}
	if !scope.project.Valid {
		var err error
		projects, err = q.WorkProjectsUsingSet(ctx, db.WorkProjectsUsingSetParams{OrganizationID: scope.org, DepartmentID: scope.department, Kind: kind})
		if err != nil {
			return err
		}
	}
	return moveTasks(ctx, q, scope.org, kind, projects, items, replacements)
}

// moveTasks replaces every item the tasks of the projects use that is not one
// of items. The caller holds LockWorkConfig. Statuses without a match need a
// replacement, else the answer is a *model.ReplacementError; a label without a
// match is taken off.
func moveTasks(ctx context.Context, q *db.Queries, org int64, kind string, projects []int64, items []db.WorkConfigItem, replacements []model.Replacement) error {
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	// Requests ask nobody: without a match they have the first status of their
	// state and no category.
	if kind == model.ConfigRequestStatus || kind == model.ConfigRequestCategory {
		if err := q.MoveWorkRequestItems(ctx, db.MoveWorkRequestItemsParams{OrganizationID: org, Kind: kind, ProjectIds: projects, ItemIds: ids}); err != nil || kind != model.ConfigRequestCategory {
			return err
		}
		// Where tasks of a category are opened moves along (TMS-51).
		if err := q.DropWorkRequestTargetCategories(ctx, db.DropWorkRequestTargetCategoriesParams{OrganizationID: org, ProjectIds: projects, ItemIds: ids}); err != nil {
			return err
		}
		return q.MoveWorkRequestTargetCategories(ctx, db.MoveWorkRequestTargetCategoriesParams{OrganizationID: org, ProjectIds: projects, ItemIds: ids})
	}
	left, err := q.WorkTaskItemsLeft(ctx, db.WorkTaskItemsLeftParams{Kind: kind, OrganizationID: org, ProjectIds: projects, ItemIds: ids})
	if err != nil {
		return err
	}
	missing := &model.ReplacementError{}
	for _, from := range left {
		to, ok := successor(kind, from, items, replacements)
		if ok && kind == model.ConfigStatus && from.Category.String != model.CategoryDone &&
			slices.ContainsFunc(items, func(it db.WorkConfigItem) bool { return it.ID == to && it.Category.String == model.CategoryDone }) {
			// A new list must not close tasks that miss their story points (TMS-30).
			n, err := q.CountUnestimatedWorkTasks(ctx, db.CountUnestimatedWorkTasksParams{OrganizationID: org, ProjectIds: projects, StatusID: from.ID})
			if err != nil {
				return err
			}
			if n > 0 {
				return closingError(ctx, q, org, projects[0])
			}
		}
		switch {
		case ok && kind == model.ConfigLabel:
			err = q.CopyWorkTaskLabel(ctx, db.CopyWorkTaskLabelParams{OrganizationID: org, ProjectIds: projects, FromID: from.ID, ToID: to})
		case ok:
			err = q.MoveWorkTasksToItem(ctx, db.MoveWorkTasksToItemParams{OrganizationID: org, Kind: kind, ProjectIds: projects, FromID: from.ID, ToID: to})
		case kind != model.ConfigLabel:
			missing.Items = append(missing.Items, model.ConfigItem{UUID: from.Uuid, Name: from.Name})
		}
		if err == nil && kind == model.ConfigLabel {
			err = q.RemoveWorkTaskLabel(ctx, db.RemoveWorkTaskLabelParams{OrganizationID: org, ProjectIds: projects, FromID: from.ID})
		}
		if err != nil {
			return err
		}
	}
	if len(missing.Items) > 0 {
		return missing
	}
	return nil
}

// successor picks the item that takes over the tasks of from: the one the
// caller chose, the one with the same name (and category), the first status of
// the category, or the default priority. Deleted tasks alone ask nobody: they
// go to the first status.
func successor(kind string, from db.WorkTaskItemsLeftRow, items []db.WorkConfigItem, replacements []model.Replacement) (int64, bool) {
	find := func(match func(db.WorkConfigItem) bool) (int64, bool) {
		if i := slices.IndexFunc(items, match); i >= 0 {
			return items[i].ID, true
		}
		return 0, false
	}
	named := func(name string, category pgtype.Text) func(db.WorkConfigItem) bool {
		return func(it db.WorkConfigItem) bool {
			return strings.EqualFold(it.Name, strings.TrimSpace(name)) && (!category.Valid || it.Category == category)
		}
	}
	for _, r := range replacements {
		if r.UUID == from.Uuid {
			if id, ok := find(named(r.Name, pgtype.Text{})); ok {
				return id, true
			}
		}
	}
	if id, ok := find(named(from.Name, from.Category)); ok {
		return id, true
	}
	return find(func(it db.WorkConfigItem) bool {
		switch kind {
		case model.ConfigStatus:
			return it.Category == from.Category || from.Tasks == 0 && !slices.ContainsFunc(items, func(o db.WorkConfigItem) bool { return o.Category == from.Category })
		case model.ConfigPriority:
			return it.IsDefault
		}
		return false
	})
}
