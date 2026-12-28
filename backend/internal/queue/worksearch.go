package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
)

// TaskWorkSearchPrune removes from the work management indexes what no longer
// has a record (TMS-77).
const TaskWorkSearchPrune = "app:work:search-prune"

// RegisterWorkSearchSchedule registers the nightly prune.
func RegisterWorkSearchSchedule(s ScheduleRegistrar) error {
	if _, err := s.Register("30 3 * * *", asynq.NewTask(TaskWorkSearchPrune, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(30*time.Minute), asynq.Unique(time.Hour), asynq.MaxRetry(3)); err != nil {
		return fmt.Errorf("queue: register work search prune: %w", err)
	}
	return nil
}

// WorkSearchPruneHandler prunes the indexes of the specs. One that fails does
// not stop the others.
func WorkSearchPruneHandler(prune func(context.Context, string) (int, error), specs []string, log *slog.Logger) asynq.HandlerFunc {
	return func(ctx context.Context, _ *asynq.Task) error {
		var errs []error
		for _, spec := range specs {
			n, err := prune(ctx, spec)
			if n > 0 {
				log.Info("work_search_pruned", "spec", spec, "count", n)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("prune %s: %w", spec, err))
			}
		}
		return errors.Join(errs...)
	}
}
