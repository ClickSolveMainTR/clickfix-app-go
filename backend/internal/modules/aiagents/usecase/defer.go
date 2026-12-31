package usecase

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	coremodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/queue"
)

const (
	// deferFor is how long a message waits in the queue when every AI call of
	// its organization is in use. Short: the customer waits too.
	deferFor = 500 * time.Millisecond
	// maxDeferAge ends the deferrals: a customer who has waited this long is
	// handed to a person, as before MCF-11.
	maxDeferAge = time.Minute
)

// deferJob sends the message back to the queue when runErr says that the
// organization's AI call limit is reached (MCF-11). The job is given back
// first, so the message can be claimed again; the retry repeats every check
// (superseded, human reply, PostAI's lock). nil: the job goes on and ends as
// for any other error.
func (s *Service) deferJob(ctx context.Context, job db.AiAgentJob, msg db.Message, runErr error) error {
	if !errors.Is(runErr, coremodel.ErrConcurrency) || time.Since(msg.CreatedAt.Time) >= maxDeferAge || queue.LastAttempt(ctx) {
		return nil
	}
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	released, err := s.Repo.Q.AIAgentRelease(releaseCtx, db.AIAgentReleaseParams{OrganizationID: job.OrganizationID, ID: job.ID})
	if err != nil || released == 0 {
		// Still claimed: a deferred message would find it taken and end silently.
		slog.WarnContext(ctx, "ai_job_release_failed", "organization_id", job.OrganizationID, "job_uuid", job.Uuid, "error", err)
		return nil
	}
	slog.InfoContext(ctx, "ai_stage", "stage", "job_deferred", "outcome", "deferred", "task", job.Task, "organization_id", job.OrganizationID,
		"message_uuid", msg.Uuid, "waited_ms", time.Since(msg.CreatedAt.Time).Milliseconds(), "retry_in_ms", deferFor.Milliseconds())
	return &queue.RetryAfterError{After: deferFor, Reason: "AI call limit of the organization is in use"}
}
