package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
)

// TaskWorkOverdueNotices tells the managers of a project that a task missed
// its due date (CF-297). A due date passes at midnight in the organization's
// time zone; looking every fifteen minutes tells them soon after.
const TaskWorkOverdueNotices = "app:work:overdue-notices"

// RegisterWorkOverdueSchedule registers the job.
func RegisterWorkOverdueSchedule(s ScheduleRegistrar) error {
	if _, err := s.Register("*/15 * * * *", asynq.NewTask(TaskWorkOverdueNotices, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(14*time.Minute), asynq.Unique(14*time.Minute), asynq.MaxRetry(1)); err != nil {
		return fmt.Errorf("queue: register work overdue notices: %w", err)
	}
	return nil
}

// WorkOverdueHandler adapts the job, which returns how many tasks it told.
func WorkOverdueHandler(run func(context.Context) (int, error), log *slog.Logger) asynq.HandlerFunc {
	return func(ctx context.Context, _ *asynq.Task) error {
		n, err := run(ctx)
		if n > 0 {
			log.Info("work_overdue_notices_sent", "count", n)
		}
		return err
	}
}
