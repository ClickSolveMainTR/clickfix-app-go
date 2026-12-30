package queue

import (
	"time"

	"github.com/hibiken/asynq"
)

// TaskMessoraSweep drops Messora connections not activated within 30
// minutes, reads connection settings hourly and purges old event ids
// (MCF-2). Scheduled only when MESSORA_CHANNEL_ENABLED.
const TaskMessoraSweep = "app:messora:sweep"

// RegisterMessoraSchedule schedules the Messora sweep every five minutes.
func RegisterMessoraSchedule(s ScheduleRegistrar) error {
	_, err := s.Register("@every 5m", asynq.NewTask(TaskMessoraSweep, []byte("{}")), asynq.Queue(QueueSync),
		asynq.Timeout(4*time.Minute), asynq.Unique(4*time.Minute), asynq.MaxRetry(1))
	return err
}
