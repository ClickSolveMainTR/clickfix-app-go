package queue

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/hibiken/asynq"
)

func TestDeferralCostsNoRetryAndKeepsItsDelay(t *testing.T) {
	t.Parallel()
	deferral := fmt.Errorf("eventdispatch: ai.conversation: %w", &RetryAfterError{After: 500 * time.Millisecond, Reason: "busy"})
	if isFailure(deferral) || !IsDeferral(deferral) {
		t.Fatal("a wrapped deferral counts as a failure")
	}
	if !isFailure(errors.New("x")) || IsDeferral(nil) {
		t.Fatal("an ordinary error is a deferral")
	}
	for _, taskType := range []string{TaskNotificationDeliver, TaskPing} {
		if d := retryDelay(7, deferral, asynq.NewTask(taskType, nil)); d != 500*time.Millisecond {
			t.Fatalf("%s: delay %s", taskType, d)
		}
	}
	if LastAttempt(context.Background()) {
		t.Fatal("a call outside the queue has no last attempt")
	}
}

func TestDelayedCheckIsShortForTheAIQueue(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]time.Duration{
		"":                aiDelayedCheck, // every queue, development
		"ai:1":            aiDelayedCheck,
		"events:3,ai:1":   aiDelayedCheck,
		"events:3,bulk:1": 0,
	} {
		if got := delayedCheck(workerQueues(value)); got != want {
			t.Errorf("%q: %s, want %s", value, got, want)
		}
	}
}
