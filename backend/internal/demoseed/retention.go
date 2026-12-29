package demoseed

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// seedRetention sets retention periods and adds the report of a run three
// months ago, so the next one is three months away (TMS-83).
func (s *seeder) seedRetention(ctx context.Context, tx pgx.Tx) error {
	ran := s.opts.Now.AddDate(0, -3, 0)
	if _, err := tx.Exec(ctx, `
		INSERT INTO work_retention_policies (organization_id, deleted_task_days, departed_member_days, channel_message_days, next_run_at)
		VALUES ($1, 180, 180, 730, $2)`, s.org.ID, ran.AddDate(0, 6, 0)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO work_destruction_reports (organization_id, started_at, finished_at, deleted_task_days, departed_member_days, channel_message_days,
		                                      deleted_tasks, task_files, channel_messages, departed_members)
		VALUES ($1, $2::timestamptz, $2::timestamptz + interval '2 minutes', 180, 180, 730, 7, 3, 42, 1)`, s.org.ID, ran)
	return err
}
