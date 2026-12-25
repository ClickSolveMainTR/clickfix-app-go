package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
)

// Alarms about suspicious access from the audit log of work management
// (TMS-86).
const (
	// TaskWorkAlertScan reads the new records.
	TaskWorkAlertScan = "app:work:alert-scan"
	// TaskWorkAlertVerify checks the hash chains; it reads the whole logs.
	TaskWorkAlertVerify = "app:work:alert-verify"
)

// RegisterWorkAlertSchedules registers both jobs.
func RegisterWorkAlertSchedules(s ScheduleRegistrar) error {
	if _, err := s.Register("@every 1m", asynq.NewTask(TaskWorkAlertScan, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(2*time.Minute), asynq.Unique(50*time.Second), asynq.MaxRetry(3)); err != nil {
		return fmt.Errorf("queue: register work alert scan: %w", err)
	}
	if _, err := s.Register("30 1 * * *", asynq.NewTask(TaskWorkAlertVerify, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(30*time.Minute), asynq.Unique(12*time.Hour), asynq.MaxRetry(3)); err != nil {
		return fmt.Errorf("queue: register work alert verify: %w", err)
	}
	return nil
}

// WorkAlertHandler adapts a job that returns how many alarms it raised.
func WorkAlertHandler(run func(context.Context) (int, error), log *slog.Logger) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		n, err := run(ctx)
		if n > 0 {
			log.Warn("work_alerts_raised", "task", t.Type(), "count", n)
		}
		return err
	}
}
