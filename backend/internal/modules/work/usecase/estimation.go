package usecase

import (
	"context"
	"errors"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// estimationKind is the changed field of a department default (TMS-30).
const estimationKind = "estimation"

var measures = []string{model.MeasureNone, model.MeasureStoryPoints}

func checkMeasure(field string, v *string) error {
	if v != nil && !slices.Contains(measures, *v) {
		return invalid(field, "invalid", "none or story_points")
	}
	return nil
}

func errStoryPointsRequired() error {
	return invalid("story_points", "required", "this task cannot be closed without story points")
}

// Estimation returns the default a department gives its projects.
func (s *Config) Estimation(ctx context.Context, org orgctx.Scope, user int64, department uuid.UUID) (model.Estimation, error) {
	scope, manage, err := s.scope(ctx, org, user, authz.TypeDepartment, department)
	if err != nil {
		return model.Estimation{}, err
	}
	out := model.Estimation{CanManage: manage}
	v, err := s.projects.q.GetWorkDepartmentEstimation(ctx, db.GetWorkDepartmentEstimationParams{
		OrganizationID: org.ID, DepartmentID: scope.department.Int64,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return model.Estimation{}, err
	}
	out.Measure = &v
	return out, nil
}

// SetEstimation saves the default of a department; a nil measure removes it.
func (s *Config) SetEstimation(ctx context.Context, org orgctx.Scope, user int64, department uuid.UUID, in model.EstimationInput) (model.Estimation, bool, error) {
	if err := checkMeasure("measure", in.Measure); err != nil {
		return model.Estimation{}, false, err
	}
	scope, manage, err := s.scope(ctx, org, user, authz.TypeDepartment, department)
	if err != nil {
		return model.Estimation{}, false, err
	}
	if !manage {
		return model.Estimation{}, false, model.ErrForbidden
	}
	changed := false
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		// Task writes read the measure under the shared form of this lock.
		if err := q.LockWorkConfig(ctx, org.ID); err != nil {
			return err
		}
		id := scope.department.Int64
		cur, err := q.GetWorkDepartmentEstimation(ctx, db.GetWorkDepartmentEstimationParams{OrganizationID: org.ID, DepartmentID: id})
		found := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		switch {
		case in.Measure == nil && !found, in.Measure != nil && found && *in.Measure == cur:
			return nil
		case in.Measure == nil:
			_, err = q.DeleteWorkDepartmentEstimation(ctx, db.DeleteWorkDepartmentEstimationParams{OrganizationID: org.ID, DepartmentID: id})
		default:
			err = q.SetWorkDepartmentEstimation(ctx, db.SetWorkDepartmentEstimationParams{
				OrganizationID: org.ID, DepartmentID: id, EstimationMeasure: *in.Measure,
			})
		}
		if err != nil {
			return err
		}
		changed = true
		ev, err := events.NewDomain(events.WorkConfigUpdated, org.ID, events.WorkPayload{EntityUUID: scope.uuid, ChangedFields: []string{estimationKind}})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity(scope.object.Type, &scope.object.ID, &scope.uuid).WithActor(user)); err != nil {
			return err
		}
		return audit.Append(ctx, q, org.ID, configAudit(user, "updated", estimationKind, scope))
	})
	if err != nil {
		return model.Estimation{}, false, err
	}
	return model.Estimation{Measure: in.Measure, CanManage: true}, changed, nil
}
