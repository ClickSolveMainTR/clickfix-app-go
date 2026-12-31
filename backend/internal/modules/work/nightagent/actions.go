package nightagent

import (
	"context"

	workusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
)

// Dispatcher sends a repository_dispatch event through the platform's App.
type Dispatcher interface {
	Dispatch(ctx context.Context, repository, eventType string, payload map[string]any) error
}

// Actions runs the agent in the customer's own GitHub Actions: it sends a
// repository_dispatch event that a workflow the customer added listens to
// (docs/work/gece-ajani.md). The workflow uses the customer's own key of the
// provider the organization approved, opens a branch and a draft pull request
// with the repository's own token and reports back to the callback URL. The
// run ends with that report, or when its time is up.
type Actions struct {
	GitHub Dispatcher
}

// Start implements workusecase.NightRunner.
func (a Actions) Start(ctx context.Context, job workusecase.NightJob) (string, error) {
	return "", a.GitHub.Dispatch(ctx, job.Repository, workusecase.NightDispatchEvent, map[string]any{
		"run":            job.Run.String(),
		"branch":         job.Branch,
		"title":          job.Title,
		"provider":       job.Provider,
		"max_minutes":    job.MaxMinutes,
		"max_cost_cents": job.MaxCostCents,
		"instructions":   Task(job, true),
		"callback_url":   job.CallbackURL,
		"callback_token": job.CallbackToken,
	})
}

// Poll implements workusecase.NightRunner; the run reports back instead.
func (Actions) Poll(context.Context, string) (workusecase.NightOutcome, error) {
	return workusecase.NightOutcome{}, nil
}

// Stop implements workusecase.NightRunner; the customer's workflow has its own timeout.
func (Actions) Stop(context.Context, string) error { return nil }
