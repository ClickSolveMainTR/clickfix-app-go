package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
)

// TaskWorkRetention announces and does the periodic destruction of work
// management data (TMS-83). It looks every day; an organization has a run
// every six months. The use case counts on one fixed hour a day.
const TaskWorkRetention = "app:work:retention"

// RegisterWorkRetentionSchedule registers the job.
func RegisterWorkRetentionSchedule(s ScheduleRegistrar) error {
	if _, err := s.Register("0 3 * * *", asynq.NewTask(TaskWorkRetention, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(2*time.Hour), asynq.Unique(12*time.Hour), asynq.MaxRetry(3)); err != nil {
		return fmt.Errorf("queue: register work retention: %w", err)
	}
	return nil
}

// WorkRetentionHandler adapts the job, which returns how many runs it finished.
func WorkRetentionHandler(run func(context.Context) (int, error), log *slog.Logger) asynq.HandlerFunc {
	return func(ctx context.Context, _ *asynq.Task) error {
		n, err := run(ctx)
		if n > 0 {
			log.Info("work_retention_completed", "count", n)
		}
		return err
	}
}
