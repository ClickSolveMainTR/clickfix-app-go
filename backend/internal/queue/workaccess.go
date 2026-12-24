package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
)

// TaskWorkAccessExpiry removes temporary work management access that has ended
// (TMS-12). Access checks look at the clock themselves, so a late run gives
// nobody extra time.
const TaskWorkAccessExpiry = "app:work:access-expiry"

// RegisterWorkAccessSchedule registers the expiry job.
func RegisterWorkAccessSchedule(s ScheduleRegistrar) error {
	if _, err := s.Register("@every 5m", asynq.NewTask(TaskWorkAccessExpiry, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(2*time.Minute), asynq.Unique(4*time.Minute), asynq.MaxRetry(3)); err != nil {
		return fmt.Errorf("queue: register work access expiry: %w", err)
	}
	return nil
}

// WorkAccessExpiryHandler adapts the sweep, which returns how much it removed.
func WorkAccessExpiryHandler(sweep func(context.Context) (int, error), log *slog.Logger) asynq.HandlerFunc {
	return func(ctx context.Context, _ *asynq.Task) error {
		n, err := sweep(ctx)
		if n > 0 {
			log.Info("work_access_expired", "count", n)
		}
		return err
	}
}
