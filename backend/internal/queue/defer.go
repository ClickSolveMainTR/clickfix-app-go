package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
)

// RetryAfterError sends a task back to its queue for After without counting
// as a failure: nothing went wrong, there was only no room for it now (an
// organization's AI call limit, MCF-11). See isFailure.
type RetryAfterError struct {
	After  time.Duration
	Reason string
}

func (e *RetryAfterError) Error() string {
	return fmt.Sprintf("retry after %s: %s", e.After, e.Reason)
}

// IsDeferral reports whether err sends the task back instead of failing it.
func IsDeferral(err error) bool {
	var deferral *RetryAfterError
	return errors.As(err, &deferral)
}

// isFailure tells asynq whether an error costs one of the task's retries.
func isFailure(err error) bool { return !IsDeferral(err) }

// LastAttempt reports whether the task of ctx has no retry left. Such a task
// must not be deferred: asynq archives a task whose retries are spent,
// whatever the error.
func LastAttempt(ctx context.Context) bool {
	retried, ok := asynq.GetRetryCount(ctx)
	limit, okLimit := asynq.GetMaxRetry(ctx)
	return ok && okLimit && retried >= limit
}

// aiDelayedCheck is how often a worker of the AI queue looks for deferred
// tasks that are due. A customer waits for them; asynq's own 5 s would be most
// of the reply's target time.
const aiDelayedCheck = 250 * time.Millisecond

// delayedCheck is the asynq DelayedTaskCheckInterval of a worker of queues
// (0: asynq's default).
func delayedCheck(queues map[string]int) time.Duration {
	if queues[QueueAI] > 0 {
		return aiDelayedCheck
	}
	return 0
}
