package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
)

// TaskWorkReportRefresh writes today's numbers of the work management reports
// (TMS-78).
const TaskWorkReportRefresh = "app:work:report-refresh"

// RegisterWorkReportSchedule refreshes every hour: a report is at most that
// old, and the last run of a day is what the day keeps.
func RegisterWorkReportSchedule(s ScheduleRegistrar) error {
	if _, err := s.Register("55 * * * *", asynq.NewTask(TaskWorkReportRefresh, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(5*time.Minute), asynq.Unique(30*time.Minute), asynq.MaxRetry(3)); err != nil {
		return fmt.Errorf("queue: register work report refresh: %w", err)
	}
	return nil
}

// WorkReportHandler adapts the refresh, which returns how many rows it wrote.
func WorkReportHandler(run func(context.Context) (int, error), log *slog.Logger) asynq.HandlerFunc {
	return func(ctx context.Context, _ *asynq.Task) error {
		n, err := run(ctx)
		if err != nil {
			return err
		}
		log.Debug("work_reports_refreshed", "rows", n)
		return nil
	}
}
