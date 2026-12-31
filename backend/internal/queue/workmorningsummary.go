package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
)

// TaskWorkMorningSummary sends the morning summary of work management
// (CF-296). It looks every ten minutes; each organization gets one a working
// day, at the start of its own working day.
const TaskWorkMorningSummary = "app:work:morning-summary"

// RegisterWorkMorningSummarySchedule registers the job.
func RegisterWorkMorningSummarySchedule(s ScheduleRegistrar) error {
	if _, err := s.Register("*/10 * * * *", asynq.NewTask(TaskWorkMorningSummary, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(9*time.Minute), asynq.Unique(9*time.Minute), asynq.MaxRetry(1)); err != nil {
		return fmt.Errorf("queue: register work morning summary: %w", err)
	}
	return nil
}

// WorkMorningSummaryHandler adapts the job, which returns how many people it
// told.
func WorkMorningSummaryHandler(run func(context.Context) (int, error), log *slog.Logger) asynq.HandlerFunc {
	return func(ctx context.Context, _ *asynq.Task) error {
		n, err := run(ctx)
		if n > 0 {
			log.Info("work_morning_summaries_sent", "count", n)
		}
		return err
	}
}
