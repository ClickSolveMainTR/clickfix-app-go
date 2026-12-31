package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// The night agent (CF-295).
const (
	NightAgentRunning   = "running"
	NightAgentSucceeded = "succeeded"
	NightAgentFailed    = "failed"

	NightRunnerManaged = "managed_agents"
	NightRunnerActions = "github_actions"
)

// Why the night agent cannot run on a project, or why a run failed.
const (
	NightReasonPlatformOff         = "platform_off"
	NightReasonPreAnalysisOff      = "pre_analysis_off"
	NightReasonNoRepository        = "no_repository"
	NightReasonAppUnavailable      = "app_unavailable"
	NightReasonAppNotInstalled     = "app_not_installed"
	NightReasonNoWritePermission   = "no_write_permission"
	NightReasonAIDisabled          = "ai_disabled"
	NightReasonAIProjectDisabled   = "ai_project_disabled"
	NightReasonNoCustomerData      = "no_customer_data"
	NightReasonProviderNotApproved = "provider_not_approved"
	NightReasonStartFailed         = "start_failed"
	NightReasonTimeout             = "timeout"
	NightReasonBudgetReached       = "budget_reached"
	NightReasonNoResult            = "no_result"
	NightReasonNoChange            = "no_change"
	NightReasonUnsafeChange        = "unsafe_change"
	NightReasonPullRequestFailed   = "pull_request_failed"
	NightReasonNotDraft            = "not_draft"
	NightReasonAgentFailed         = "agent_failed"
)

// ErrNightAgentUnavailable: the agent cannot be turned on; the settings say why.
var ErrNightAgentUnavailable = errors.New("the night agent cannot run on this project")

// ErrNightAgentRunNotFound: no running run has that id and token.
var ErrNightAgentRunNotFound = errors.New("night agent run not found")

// NightAgentProviders are the AI providers the agent may run on.
var NightAgentProviders = []string{"anthropic", "openai"}

// NightAgentSettings are a project's night agent settings, with what keeps it
// from running.
type NightAgentSettings struct {
	Enabled      bool   `json:"enabled"`
	Provider     string `json:"provider"`
	Runner       string `json:"runner"`
	MaxRuns      int    `json:"max_runs"`
	MaxMinutes   int    `json:"max_minutes"`
	MaxCostCents int    `json:"max_cost_cents"`
	// Reasons are the codes that keep it from running; empty when it can.
	Reasons   []string `json:"reasons"`
	CanManage bool     `json:"can_manage"`
}

// NightAgentSettingsInput changes them.
type NightAgentSettingsInput struct {
	Enabled      *bool   `json:"enabled"`
	Provider     *string `json:"provider"`
	MaxRuns      *int    `json:"max_runs"`
	MaxMinutes   *int    `json:"max_minutes"`
	MaxCostCents *int    `json:"max_cost_cents"`
}

// NightAgentRun is one run, on one request.
type NightAgentRun struct {
	UUID           uuid.UUID         `json:"uuid"`
	Request        NightAgentRequest `json:"request"`
	Status         string            `json:"status"`
	Reason         string            `json:"reason"`
	Runner         string            `json:"runner"`
	Provider       string            `json:"provider"`
	Branch         string            `json:"branch"`
	PullRequestURL string            `json:"pull_request_url"`
	PreviewURL     string            `json:"preview_url"`
	Summary        string            `json:"summary"`
	Tests          string            `json:"tests"`
	CostCents      int               `json:"cost_cents"`
	CreatedAt      time.Time         `json:"created_at"`
	FinishedAt     *time.Time        `json:"finished_at"`
}

// NightAgentRequest names the request of a run.
type NightAgentRequest struct {
	UUID    uuid.UUID `json:"uuid"`
	Number  int64     `json:"number"`
	Subject string    `json:"subject"`
}

// NightAgentResult is what a GitHub Actions run reports back.
type NightAgentResult struct {
	Status         string `json:"status"`
	Reason         string `json:"reason"`
	PullRequestURL string `json:"pull_request_url"`
	PreviewURL     string `json:"preview_url"`
	Summary        string `json:"summary"`
	Tests          string `json:"tests"`
}
