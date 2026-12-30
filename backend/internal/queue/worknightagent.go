package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
)

// TaskWorkNightAgent runs the night agent of work management (CF-295): every
// ten minutes it finishes the runs that ended and, on projects that turned it
// on, starts new ones outside working hours.
const TaskWorkNightAgent = "app:work:night-agent"

// RegisterWorkNightAgentSchedule registers the job.
func RegisterWorkNightAgentSchedule(s ScheduleRegistrar) error {
	if _, err := s.Register("*/10 * * * *", asynq.NewTask(TaskWorkNightAgent, []byte("{}")),
		asynq.Queue(QueueMaintenance), asynq.Timeout(9*time.Minute), asynq.Unique(9*time.Minute), asynq.MaxRetry(1)); err != nil {
		return fmt.Errorf("queue: register work night agent: %w", err)
	}
	return nil
}

// WorkNightAgentHandler adapts the job, which returns how many runs it started.
func WorkNightAgentHandler(run func(context.Context) (int, error), log *slog.Logger) asynq.HandlerFunc {
	return func(ctx context.Context, _ *asynq.Task) error {
		n, err := run(ctx)
		if n > 0 {
			log.Info("work_night_agent_runs_started", "count", n)
		}
		return err
	}
}
