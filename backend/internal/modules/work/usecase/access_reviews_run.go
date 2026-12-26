package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// reviewDays is how long the managers have for a review.
const reviewDays = 14

// AccessReviewRun makes the reviews of a quarter once it has begun (TMS-88).
// A day the job did not run is made up for the next time.
type AccessReviewRun struct {
	pool     *pgxpool.Pool
	q        *db.Queries
	module   *Service
	activity *activity.Recorder
	// Now is the clock; tests set it.
	Now func() time.Time
}

// NewAccessReviewRun builds the job.
func NewAccessReviewRun(pool *pgxpool.Pool, q *db.Queries, module *Service, rec *activity.Recorder) *AccessReviewRun {
	return &AccessReviewRun{pool: pool, q: q, module: module, activity: rec, Now: time.Now}
}

// Run makes what is due and returns how many reviews that were. One
// organization that fails does not keep the others from getting theirs. An
// organization without the module waits: it gets the reviews of the quarter in
// which the module comes back.
func (s *AccessReviewRun) Run(ctx context.Context) (int, error) {
	now := s.Now().UTC()
	due, err := s.q.WorkAccessReviewsDue(ctx, stamp(now))
	if err != nil {
		return 0, err
	}
	count := 0
	var failed error
	for _, org := range due {
		if err := s.module.Gate(ctx, org); errors.Is(err, entitlement.ErrDenied) {
			continue
		} else if err != nil {
			failed = errors.Join(failed, fmt.Errorf("access reviews of organization %d: %w", org, err))
			continue
		}
		entries, err := s.create(ctx, org, now)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("access reviews of organization %d: %w", org, err))
			continue
		}
		for _, e := range entries {
			s.activity.Record(orgctx.WithOrganizationID(ctx, org), nil, e.Action, e.Resource, &e.ResourceUUID, e.Payload, nil)
		}
		count += len(entries)
	}
	return count, failed
}

// create makes the reviews of one organization, all or none.
func (s *AccessReviewRun) create(ctx context.Context, org int64, now time.Time) ([]audit.Entry, error) {
	var entries []audit.Entry
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.StartWorkAccessReviews(ctx, db.StartWorkAccessReviewsParams{OrganizationID: org, Now: stamp(now), NextRunAt: stamp(nextQuarter(now))}); err != nil {
			return err
		}
		rows, err := q.CreateWorkAccessReviews(ctx, db.CreateWorkAccessReviewsParams{
			OrganizationID: org, Period: pgtype.Date{Time: quarter(now), Valid: true}, CreatedAt: stamp(now), DueAt: stamp(now.AddDate(0, 0, reviewDays)),
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			payload := map[string]any{"people": r.People}
			if r.DepartmentUuid.Valid {
				payload["department_uuid"] = r.DepartmentUuid.String()
			}
			e := reviewEntry(audit.System(), "created", r.Uuid, payload)
			if err := enqueueReview(ctx, q, org, "work_access_review", r.ID, nil, e); err != nil {
				return err
			}
			entries = append(entries, e)
		}
		return audit.Append(ctx, q, org, entries...)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil // turned off, or made by another worker
	}
	return entries, err
}

// quarter is the first day of the quarter t is in, in UTC.
func quarter(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month()-(t.Month()-1)%3, 1, 0, 0, 0, 0, time.UTC)
}

func nextQuarter(t time.Time) time.Time { return quarter(t).AddDate(0, 3, 0) }
