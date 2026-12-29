package demoseed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// seedAccessReviews turns the quarterly access reviews on (TMS-88) and adds
// those of the first department: a completed one of the last quarter and an
// open one of this quarter.
func (s *seeder) seedAccessReviews(ctx context.Context, tx pgx.Tx) error {
	now := s.opts.Now.UTC()
	quarter := time.Date(now.Year(), now.Month()-(now.Month()-1)%3, 1, 0, 0, 0, 0, time.UTC)
	if _, err := tx.Exec(ctx, `INSERT INTO work_access_review_settings (organization_id, enabled, next_run_at) VALUES ($1, true, $2)`,
		s.org.ID, quarter.AddDate(0, 3, 0)); err != nil {
		return err
	}
	for _, period := range []time.Time{quarter.AddDate(0, -3, 0), quarter} {
		if _, err := tx.Exec(ctx, `
			WITH department AS (
			    SELECT dm.department_id FROM department_members dm WHERE dm.organization_id = $1 ORDER BY dm.department_id LIMIT 1
			), review AS (
			    INSERT INTO work_access_reviews (organization_id, department_id, period, created_at, due_at)
			    SELECT $1, department_id, $2::timestamptz::date, $2::timestamptz, $2::timestamptz + interval '14 days' FROM department
			    RETURNING id, department_id
			)
			INSERT INTO work_access_review_people (organization_id, review_id, user_id, reviewed_at, reviewed_by)
			SELECT $1, r.id, dm.user_id, CASE WHEN $3 THEN $2::timestamptz + interval '3 days' END,
			       CASE WHEN $3 THEN (SELECT min(om.user_id) FROM organization_members om WHERE om.organization_id = $1 AND om.user_id <> dm.user_id) END
			FROM review r JOIN department_members dm ON dm.organization_id = $1 AND dm.department_id = r.department_id`,
			s.org.ID, period, period.Before(quarter)); err != nil {
			return err
		}
	}
	return nil
}
