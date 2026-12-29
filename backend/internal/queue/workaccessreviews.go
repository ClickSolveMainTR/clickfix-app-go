package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
)

// TaskWorkAccessReviews makes the quarterly access reviews of work management
// (TMS-88). It looks every day, so a missed first day of a quarter is made up.
const TaskWorkAccessReviews = "app:work:access-reviews"

// RegisterWorkAccessReviewSchedule registers the job.
func RegisterWorkAccessReviewSchedule(s ScheduleRegistrar) error {
	if _, err := s.Register("0 4 * * *", asynq.NewTask(TaskWorkAccessReviews, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(30*time.Minute), asynq.Unique(12*time.Hour), asynq.MaxRetry(3)); err != nil {
		return fmt.Errorf("queue: register work access reviews: %w", err)
	}
	return nil
}

// WorkAccessReviewHandler adapts the job, which returns how many reviews it made.
func WorkAccessReviewHandler(run func(context.Context) (int, error), log *slog.Logger) asynq.HandlerFunc {
	return func(ctx context.Context, _ *asynq.Task) error {
		n, err := run(ctx)
		if n > 0 {
			log.Info("work_access_reviews_created", "count", n)
		}
		return err
	}
}
