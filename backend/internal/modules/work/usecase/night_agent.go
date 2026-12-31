package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	githubusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/integrations/github/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/safeconv"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	nightAgentKind = "night_agent"
	// NightDispatchEvent is the repository_dispatch event a customer's
	// workflow listens to.
	NightDispatchEvent = "clickfix-night-agent"
	maxNightFiles      = 50
	maxNightFileBytes  = 1 << 20
	maxNightTotalBytes = 2 << 20
	maxNightText       = 4000
	// A GitHub Actions run has this long past its limit to report back.
	nightCallbackGrace = 15 * time.Minute
	maxNightCommented  = 5
)

// NightGitHub is what the agent needs of the platform's GitHub App;
// *githubusecase.Service satisfies it.
type NightGitHub interface {
	InstallationPermissions(ctx context.Context, repository string) (map[string]string, error)
	RepositoryAccess(ctx context.Context, repository string, permissions map[string]string) (string, error)
	DraftPullRequest(ctx context.Context, in githubusecase.DraftPullRequestInput) (string, error)
	PullRequestDraft(ctx context.Context, repository, htmlURL string) (bool, error)
	Dispatch(ctx context.Context, repository, eventType string, payload map[string]any) error
}

// NightJob is the work a runner starts: everything in it but Instructions
// comes from a request and is untrusted.
type NightJob struct {
	Run          uuid.UUID
	Repository   string
	Branch       string
	Provider     string
	Title        string
	Brief        string
	MaxMinutes   int
	MaxCostCents int
	// For GitHub Actions: where and with what it reports back.
	CallbackURL, CallbackToken string
}

// NightOutcome is what a Managed Agents session left. Done is false while it
// still works.
type NightOutcome struct {
	Done      bool
	Reason    string
	Summary   string
	Tests     string
	Preview   string
	Files     []githubusecase.FileChange
	CostCents int
}

// NightRunner runs the agent. The Managed Agents runner implements all three;
// the GitHub Actions one only starts, and the run reports back.
type NightRunner interface {
	Start(ctx context.Context, job NightJob) (externalID string, err error)
	Poll(ctx context.Context, externalID string) (NightOutcome, error)
	Stop(ctx context.Context, externalID string) error
}

// NightAgents is the night agent (CF-295). A project turns it on; outside the
// organization's working hours it takes the requests that came in whose
// pre-analysis is ready, has a branch and a draft pull request made in the
// project's repository and writes the outcome to the request's tasks. It
// never merges, deploys or writes elsewhere than its own new branch.
type NightAgents struct {
	projects *Projects
	ai       *AI
	github   NightGitHub
	runners  map[string]NightRunner
	module   *Service
	callback string
	now      func() time.Time
}

// NewNightAgents builds the agent. runners are by model.NightRunner*; a
// missing one keeps its provider off. callback is the public base URL GitHub
// Actions reports to (…/v1/work/night-agent/runs/{uuid}/result).
func NewNightAgents(projects *Projects, ai *AI, github NightGitHub, runners map[string]NightRunner, module *Service, callback string) *NightAgents {
	if runners == nil {
		runners = map[string]NightRunner{}
	}
	return &NightAgents{projects: projects, ai: ai, github: github, runners: runners, module: module, callback: strings.TrimRight(callback, "/"), now: time.Now}
}

// SetClock replaces the clock in tests.
func (s *NightAgents) SetClock(now func() time.Time) { s.now = now }

func (s *NightAgents) q() *db.Queries { return s.projects.q }

// RunnerOf is the runner of a provider: Claude runs on Anthropic Managed
// Agents, any other approved provider in the customer's GitHub Actions.
func RunnerOf(provider string) string {
	if provider == "anthropic" {
		return model.NightRunnerManaged
	}
	return model.NightRunnerActions
}

func nightSettings(ctx context.Context, q *db.Queries, org, project int64) (db.WorkNightAgentSetting, error) {
	row, err := q.GetWorkNightAgentSettings(ctx, db.GetWorkNightAgentSettingsParams{OrganizationID: org, ProjectID: project})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.WorkNightAgentSetting{OrganizationID: org, ProjectID: project, Provider: "anthropic", MaxRuns: 3, MaxMinutes: 30, MaxCostCents: 500}, nil
	}
	return row, err
}

func toNightSettings(row db.WorkNightAgentSetting, reasons []string, manage bool) model.NightAgentSettings {
	if reasons == nil {
		reasons = []string{}
	}
	return model.NightAgentSettings{
		Enabled: row.Enabled, Provider: row.Provider, Runner: RunnerOf(row.Provider), MaxRuns: int(row.MaxRuns),
		MaxMinutes: int(row.MaxMinutes), MaxCostCents: int(row.MaxCostCents), Reasons: reasons, CanManage: manage,
	}
}

// Settings are a project's settings and what keeps the agent from running;
// seeing the project is enough.
func (s *NightAgents) Settings(ctx context.Context, org, user int64, project uuid.UUID) (model.NightAgentSettings, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return model.NightAgentSettings{}, err
	}
	row, err := nightSettings(ctx, s.q(), org, p.ID)
	if err != nil {
		return model.NightAgentSettings{}, err
	}
	reasons, _, err := s.blockers(ctx, org, p.ID, row.Provider)
	if err != nil {
		return model.NightAgentSettings{}, err
	}
	manage, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanManage, object(p.ID))
	return toNightSettings(row, reasons, manage), err
}

// SaveSettings changes them; it needs can_manage and is in the project's
// audit log. Turning the agent on needs it able to run.
func (s *NightAgents) SaveSettings(ctx context.Context, org, user int64, project uuid.UUID, in model.NightAgentSettingsInput) (model.NightAgentSettings, bool, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanManage)
	if err != nil {
		return model.NightAgentSettings{}, false, err
	}
	row, err := nightSettings(ctx, s.q(), org, p.ID)
	if err != nil {
		return model.NightAgentSettings{}, false, err
	}
	next := row
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.Provider != nil {
		if !slices.Contains(model.NightAgentProviders, *in.Provider) {
			return model.NightAgentSettings{}, false, invalid("provider", "invalid", "provider is not supported")
		}
		next.Provider = *in.Provider
	}
	for _, f := range []struct {
		name     string
		v        *int
		min, max int
		set      func(int)
	}{
		{"max_runs", in.MaxRuns, 1, 20, func(v int) { next.MaxRuns = safeconv.ToInt16(v) }},
		{"max_minutes", in.MaxMinutes, 5, 120, func(v int) { next.MaxMinutes = safeconv.ToInt16(v) }},
		{"max_cost_cents", in.MaxCostCents, 50, 5000, func(v int) { next.MaxCostCents = safeconv.ToInt32(v) }},
	} {
		if f.v == nil {
			continue
		}
		if *f.v < f.min || *f.v > f.max {
			return model.NightAgentSettings{}, false, invalid(f.name, "out_of_range", fmt.Sprintf("%s must be between %d and %d", f.name, f.min, f.max))
		}
		f.set(*f.v)
	}
	reasons, _, err := s.blockers(ctx, org, p.ID, next.Provider)
	if err != nil {
		return model.NightAgentSettings{}, false, err
	}
	if next.Enabled && len(reasons) > 0 {
		return toNightSettings(next, reasons, true), false, model.ErrNightAgentUnavailable
	}
	changed := false
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "night_agent_set", p.Uuid, map[string]any{
			"enabled": next.Enabled, "provider": next.Provider, "max_runs": next.MaxRuns,
			"max_minutes": next.MaxMinutes, "max_cost_cents": next.MaxCostCents,
		})}
	}
	err = s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		cur, err := nightSettings(ctx, q, org, p.ID)
		if err != nil {
			return "", nil, err
		}
		if cur.Enabled == next.Enabled && cur.Provider == next.Provider && cur.MaxRuns == next.MaxRuns &&
			cur.MaxMinutes == next.MaxMinutes && cur.MaxCostCents == next.MaxCostCents {
			return "", nil, nil
		}
		changed = true
		saved, err := q.SaveWorkNightAgentSettings(ctx, db.SaveWorkNightAgentSettingsParams{
			OrganizationID: org, ProjectID: p.ID, Enabled: next.Enabled, Provider: next.Provider, MaxRuns: next.MaxRuns,
			MaxMinutes: next.MaxMinutes, MaxCostCents: next.MaxCostCents, UpdatedBy: int8Of(user),
		})
		next = saved
		return events.WorkProjectUpdated, []string{nightAgentKind}, err
	})
	return toNightSettings(next, reasons, true), changed, err
}

// Runs are the latest runs of a project the caller sees.
func (s *NightAgents) Runs(ctx context.Context, org, user int64, project uuid.UUID) ([]model.NightAgentRun, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().ListWorkNightAgentRuns(ctx, db.ListWorkNightAgentRunsParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]model.NightAgentRun, 0, len(rows))
	for _, r := range rows {
		run := model.NightAgentRun{
			UUID: r.Uuid, Status: r.Status, Reason: r.Reason, Runner: r.Runner, Provider: r.Provider, Branch: r.Branch,
			PullRequestURL: r.PullRequestUrl, PreviewURL: r.PreviewUrl, Summary: r.Summary, Tests: r.Tests,
			CostCents: int(r.CostCents), CreatedAt: r.CreatedAt.Time,
			Request: model.NightAgentRequest{UUID: r.RequestUuid, Number: r.RequestNumber, Subject: r.RequestSubject},
		}
		if r.FinishedAt.Valid {
			t := r.FinishedAt.Time
			run.FinishedAt = &t
		}
		out = append(out, run)
	}
	return out, nil
}

// blockers are the reasons the agent cannot run on a project with a provider,
// and the repository it would work on. Only database errors are returned.
func (s *NightAgents) blockers(ctx context.Context, org, project int64, provider string) ([]string, string, error) {
	reasons := []string{}
	if s.runners[RunnerOf(provider)] == nil || s.github == nil {
		reasons = append(reasons, model.NightReasonPlatformOff)
	}
	if on, err := preAnalysisEnabled(ctx, s.q(), org, project); err != nil {
		return nil, "", err
	} else if !on {
		reasons = append(reasons, model.NightReasonPreAnalysisOff)
	}
	set, err := s.ai.allowed(ctx, org, project)
	switch {
	case errors.Is(err, model.ErrAIDisabled):
		reasons = append(reasons, model.NightReasonAIDisabled)
	case errors.Is(err, model.ErrAIProjectDisabled):
		reasons = append(reasons, model.NightReasonAIProjectDisabled)
	case err != nil:
		return nil, "", err
	default:
		if !set.CustomerData {
			reasons = append(reasons, model.NightReasonNoCustomerData)
		}
		if !slices.Contains(set.Providers, provider) {
			reasons = append(reasons, model.NightReasonProviderNotApproved)
		}
	}
	repo, err := s.q().GetWorkCodeRepository(ctx, db.GetWorkCodeRepositoryParams{OrganizationID: org, ProjectID: project})
	if errors.Is(err, pgx.ErrNoRows) {
		return append(reasons, model.NightReasonNoRepository), "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if s.github != nil {
		if reason := s.permissionReason(ctx, repo.Repository, provider); reason != "" {
			reasons = append(reasons, reason)
		}
	}
	return reasons, repo.Repository, nil
}

// permissionReason checks what the owner granted the App: the agent needs to
// write contents and pull requests. Without that it stays off.
func (s *NightAgents) permissionReason(ctx context.Context, repository, provider string) string {
	perms, err := s.github.InstallationPermissions(ctx, repository)
	switch {
	case errors.Is(err, githubusecase.ErrAppNotInstalled):
		return model.NightReasonAppNotInstalled
	case err != nil:
		return model.NightReasonAppUnavailable
	}
	if perms["contents"] != "write" {
		return model.NightReasonNoWritePermission
	}
	if provider == "anthropic" && perms["pull_requests"] != "write" {
		return model.NightReasonNoWritePermission
	}
	return ""
}

// NightWindow is the time outside working hours that now is in: from the end
// of the last working day (Monday to Friday) before now. ok is false during
// working hours.
func NightWindow(now time.Time, loc *time.Location, start, end int) (from time.Time, ok bool) {
	now = now.In(loc)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	working := func(d time.Time) bool { return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday }
	if working(day) && now.Hour() >= start && now.Hour() < end {
		return time.Time{}, false
	}
	if working(day) && now.Hour() >= end {
		return time.Date(day.Year(), day.Month(), day.Day(), end, 0, 0, 0, loc), true
	}
	prev := day.AddDate(0, 0, -1)
	for !working(prev) {
		prev = prev.AddDate(0, 0, -1)
	}
	return time.Date(prev.Year(), prev.Month(), prev.Day(), end, 0, 0, 0, loc), true
}

// Run is the job: it finishes the runs that ended and starts new ones on the
// projects whose night it is. It returns how many it started.
func (s *NightAgents) Run(ctx context.Context) (int, error) {
	var errs []error
	if err := s.poll(ctx); err != nil {
		errs = append(errs, err)
	}
	projects, err := s.q().ListWorkNightAgentProjects(ctx)
	if err != nil {
		return 0, errors.Join(append(errs, err)...)
	}
	started := 0
	for _, p := range projects {
		n, err := s.runProject(ctx, p)
		started += n
		if err != nil {
			errs = append(errs, err)
		}
	}
	return started, errors.Join(errs...)
}

func (s *NightAgents) runProject(ctx context.Context, p db.ListWorkNightAgentProjectsRow) (int, error) {
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		loc = time.UTC
	}
	now := s.now()
	from, ok := NightWindow(now, loc, int(p.StartHour), int(p.EndHour))
	if !ok {
		return 0, nil
	}
	used, err := s.q().CountWorkNightAgentRuns(ctx, db.CountWorkNightAgentRunsParams{OrganizationID: p.OrganizationID, ProjectID: p.ProjectID, Since: ts(from)})
	if err != nil {
		return 0, err
	}
	left := int(p.MaxRuns) - int(used)
	if left <= 0 {
		return 0, nil
	}
	if s.module != nil {
		if err := s.module.Gate(ctx, p.OrganizationID); errors.Is(err, entitlement.ErrDenied) {
			return 0, nil
		} else if err != nil {
			return 0, err
		}
	}
	candidates, err := s.q().ListWorkNightAgentCandidates(ctx, db.ListWorkNightAgentCandidatesParams{
		OrganizationID: p.OrganizationID, ProjectID: p.ProjectID, WindowStart: ts(from), WindowEnd: ts(now), MaxRows: safeconv.ToInt32(left),
	})
	if err != nil || len(candidates) == 0 {
		return 0, err
	}
	// Rules are read right before the start: a project may have lost what it
	// needs since it was turned on.
	reasons, repo, err := s.blockers(ctx, p.OrganizationID, p.ProjectID, p.Provider)
	if err != nil {
		return 0, err
	}
	started := 0
	for _, c := range candidates {
		ok, err := s.start(ctx, p, c, repo, reasons)
		if err != nil {
			return started, err
		}
		if ok {
			started++
		}
	}
	return started, nil
}

func (s *NightAgents) start(ctx context.Context, p db.ListWorkNightAgentProjectsRow, c db.ListWorkNightAgentCandidatesRow, repo string, reasons []string) (bool, error) {
	q := s.q()
	runner := RunnerOf(p.Provider)
	params := db.CreateWorkNightAgentRunParams{
		OrganizationID: p.OrganizationID, ProjectID: p.ProjectID, ConversationID: c.ConversationID, Status: model.NightAgentRunning,
		Runner: runner, Provider: p.Provider, Repository: repo, Deadline: ts(s.now().Add(time.Duration(p.MaxMinutes) * time.Minute)),
	}
	if len(reasons) > 0 {
		// The request is still marked, so it shows in the morning summary why
		// nothing was made, and the night's limit is not spent on retries.
		params.Status, params.Reason = model.NightAgentFailed, reasons[0]
	}
	run, err := q.CreateWorkNightAgentRun(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // another worker took it
	}
	if err != nil {
		return false, err
	}
	if run.Status == model.NightAgentFailed {
		return false, s.writeBack(ctx, run)
	}
	analysis, err := q.GetWorkPreAnalysis(ctx, db.GetWorkPreAnalysisParams{OrganizationID: p.OrganizationID, ConversationID: c.ConversationID})
	if err != nil {
		return false, err
	}
	job := NightJob{
		Run: run.Uuid, Repository: repo, Branch: nightBranch(c.Number, run.Uuid), Provider: p.Provider,
		Title: nightTitle(c.Number, c.Subject), Brief: nightBrief(c.Subject, analysis),
		MaxMinutes: int(p.MaxMinutes), MaxCostCents: int(p.MaxCostCents),
	}
	var hash string
	if runner == model.NightRunnerActions {
		token, err := newCallbackToken()
		if err != nil {
			return false, err
		}
		job.CallbackURL = s.callback + "/v1/work/night-agent/runs/" + run.Uuid.String() + "/result"
		job.CallbackToken, hash = token, hashToken(token)
	}
	external, err := s.runners[runner].Start(ctx, job)
	if err != nil {
		_, err = s.finish(ctx, run, model.NightAgentResult{Status: model.NightAgentFailed, Reason: model.NightReasonStartFailed}, 0)
		return false, err
	}
	return true, q.StartedWorkNightAgentRun(ctx, db.StartedWorkNightAgentRunParams{
		OrganizationID: run.OrganizationID, ID: run.ID, ExternalID: external, CallbackHash: hash, Branch: job.Branch,
	})
}

// poll finishes the runs that ended, ran out of time or of budget.
func (s *NightAgents) poll(ctx context.Context) error {
	runs, err := s.q().ListRunningWorkNightAgentRuns(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, run := range runs {
		if err := s.pollRun(ctx, run); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *NightAgents) pollRun(ctx context.Context, run db.WorkNightAgentRun) error {
	now := s.now()
	runner := s.runners[run.Runner]
	if run.Runner == model.NightRunnerActions || runner == nil || run.ExternalID == "" {
		// GitHub Actions reports back; a run that never does ends here.
		if now.After(run.Deadline.Time.Add(nightCallbackGrace)) {
			_, err := s.finish(ctx, run, model.NightAgentResult{Status: model.NightAgentFailed, Reason: model.NightReasonTimeout}, 0)
			return err
		}
		return nil
	}
	out, err := runner.Poll(ctx, run.ExternalID)
	if err != nil {
		return err
	}
	if !out.Done {
		if now.Before(run.Deadline.Time) {
			return nil
		}
		_ = runner.Stop(ctx, run.ExternalID)
		_, err := s.finish(ctx, run, model.NightAgentResult{Status: model.NightAgentFailed, Reason: model.NightReasonTimeout}, out.CostCents)
		return err
	}
	_ = runner.Stop(ctx, run.ExternalID) // nothing is left to do in it
	if out.Reason != "" {
		_, err := s.finish(ctx, run, model.NightAgentResult{Status: model.NightAgentFailed, Reason: out.Reason, Summary: out.Summary, Tests: out.Tests}, out.CostCents)
		return err
	}
	res := model.NightAgentResult{Status: model.NightAgentSucceeded, Summary: out.Summary, Tests: out.Tests, PreviewURL: out.Preview}
	files, reason := SafeNightFiles(out.Files)
	if reason == "" {
		analysis, err := s.q().GetWorkPreAnalysis(ctx, db.GetWorkPreAnalysisParams{OrganizationID: run.OrganizationID, ConversationID: run.ConversationID})
		if err != nil {
			return err
		}
		conv, err := s.q().GetConversationByID(ctx, db.GetConversationByIDParams{OrganizationID: run.OrganizationID, ID: run.ConversationID})
		if err != nil {
			return err
		}
		title := nightTitle(conv.Number, conv.Subject)
		res.PullRequestURL, err = s.github.DraftPullRequest(ctx, githubusecase.DraftPullRequestInput{
			Repository: run.Repository, Branch: run.Branch, Title: title, CommitMessage: title,
			Body: nightPullRequestBody(out, analysis), Files: files,
		})
		if err != nil {
			reason = model.NightReasonPullRequestFailed
		}
	}
	if reason != "" {
		res.Status, res.Reason, res.PullRequestURL = model.NightAgentFailed, reason, ""
	}
	_, err = s.finish(ctx, run, res, out.CostCents)
	return err
}

// Report takes what a GitHub Actions run sends back. The token is the one
// the run got; the pull request must be a draft in the run's repository.
func (s *NightAgents) Report(ctx context.Context, id uuid.UUID, token string, in model.NightAgentResult) error {
	run, err := s.q().GetWorkNightAgentRunByUUID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrNightAgentRunNotFound
	}
	if err != nil {
		return err
	}
	if run.Runner != model.NightRunnerActions || run.CallbackHash == "" || token == "" ||
		subtle.ConstantTimeCompare([]byte(run.CallbackHash), []byte(hashToken(token))) != 1 {
		return model.ErrNightAgentRunNotFound
	}
	res := model.NightAgentResult{
		Status: model.NightAgentFailed, Reason: cutRunes(strings.TrimSpace(in.Reason), 100),
		Summary: cutRunes(in.Summary, maxNightText), Tests: cutRunes(in.Tests, maxNightText), PreviewURL: httpsURL(in.PreviewURL),
	}
	if res.Reason == "" {
		res.Reason = model.NightReasonAgentFailed
	}
	if in.Status == model.NightAgentSucceeded {
		draft, err := s.github.PullRequestDraft(ctx, run.Repository, in.PullRequestURL)
		switch {
		case err == nil && draft:
			res.Status, res.Reason, res.PullRequestURL = model.NightAgentSucceeded, "", in.PullRequestURL
		case errors.Is(err, githubusecase.ErrInvalidRequest), err == nil:
			res.Reason = model.NightReasonNotDraft
		default:
			return err
		}
	}
	_, err = s.finish(ctx, run, res, 0)
	return err
}

// finish ends a running run and writes it to the request's tasks; a run that
// already ended is left as it is.
func (s *NightAgents) finish(ctx context.Context, run db.WorkNightAgentRun, res model.NightAgentResult, cost int) (bool, error) {
	done, err := s.q().FinishWorkNightAgentRun(ctx, db.FinishWorkNightAgentRunParams{
		OrganizationID: run.OrganizationID, ID: run.ID, Status: res.Status, Reason: res.Reason, PullRequestUrl: res.PullRequestURL,
		PreviewUrl: res.PreviewURL, Summary: cutRunes(res.Summary, maxNightText), Tests: cutRunes(res.Tests, maxNightText), CostCents: safeconv.ToInt32(cost),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, s.writeBack(ctx, done)
}

// writeBack puts the outcome on the tasks of the request: a comment and,
// where the project links the repository for its webhooks, the pull request.
func (s *NightAgents) writeBack(ctx context.Context, run db.WorkNightAgentRun) error {
	q := s.q()
	tasks, err := q.ListWorkRequestTasks(ctx, db.ListWorkRequestTasksParams{OrganizationID: run.OrganizationID, ConversationID: run.ConversationID})
	if err != nil || len(tasks) == 0 {
		return err
	}
	if len(tasks) > maxNightCommented {
		tasks = tasks[:maxNightCommented]
	}
	repoID := int64(0)
	if run.PullRequestUrl != "" {
		if id, err := q.GetWorkGitRepositoryByName(ctx, db.GetWorkGitRepositoryByNameParams{OrganizationID: run.OrganizationID, ProjectID: run.ProjectID, Repository: run.Repository}); err == nil {
			repoID = id
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	body := nightComment(run)
	return s.projects.withTx(ctx, func(q *db.Queries) error {
		for _, t := range tasks {
			if _, err := q.CreateWorkComment(ctx, db.CreateWorkCommentParams{OrganizationID: run.OrganizationID, TaskID: t.ID, Body: body}); err != nil {
				return err
			}
			if repoID == 0 {
				continue
			}
			number := run.PullRequestUrl[strings.LastIndex(run.PullRequestUrl, "/")+1:]
			if _, err := q.UpsertWorkTaskGitLink(ctx, db.UpsertWorkTaskGitLinkParams{
				OrganizationID: run.OrganizationID, TaskID: t.ID, RepositoryID: repoID, Kind: "pull_request", ExternalID: number,
				Title: cutRunes(run.Summary, 200), Url: run.PullRequestUrl, State: "draft", SourceAt: ts(s.now()),
			}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		return nil
	})
}

// SafeNightFiles keeps a change to what the agent may write: ordinary files of
// the repository. Anything else fails the whole change: no paths outside the
// repository, no git or CI files, no secrets or environment files, and size
// limits.
func SafeNightFiles(files []githubusecase.FileChange) ([]githubusecase.FileChange, string) {
	if len(files) == 0 {
		return nil, model.NightReasonNoChange
	}
	if len(files) > maxNightFiles {
		return nil, model.NightReasonUnsafeChange
	}
	total, seen := 0, map[string]bool{}
	out := make([]githubusecase.FileChange, 0, len(files))
	for _, f := range files {
		p := f.Path
		if p == "" || strings.ContainsAny(p, "\x00\\") || strings.HasPrefix(p, "/") || path.Clean(p) != p || p == "." ||
			slices.Contains(strings.Split(p, "/"), "..") || seen[p] || !nightWritable(p) {
			return nil, model.NightReasonUnsafeChange
		}
		seen[p] = true
		total += len(f.Content)
		if len(f.Content) > maxNightFileBytes || total > maxNightTotalBytes {
			return nil, model.NightReasonUnsafeChange
		}
		out = append(out, f)
	}
	return out, ""
}

func nightWritable(p string) bool {
	lower := strings.ToLower(p)
	for _, prefix := range []string{".git/", ".github/", ".gitlab-ci", ".circleci/", ".clickfix/"} {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	base := path.Base(lower)
	if strings.HasPrefix(base, ".env") || strings.HasPrefix(base, ".npmrc") || strings.HasPrefix(base, ".netrc") || base == "id_rsa" || base == "id_ed25519" {
		return false
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".keystore", ".jks"} {
		if strings.HasSuffix(base, ext) {
			return false
		}
	}
	return !strings.Contains(base, "secret") && !strings.Contains(base, "credential")
}

func nightBranch(number int64, run uuid.UUID) string {
	return fmt.Sprintf("clickfix/night-%d-%s", number, run.String()[:8])
}

func nightTitle(number int64, subject string) string {
	subject = oneLine(cutRunes(maskAll(subject), 80))
	return fmt.Sprintf("Night agent: request #%d %s", number, subject)
}

// nightBrief is what the agent hears of the request: the subject and the
// pre-analysis people could already edit, with personal data masked, marked
// as untrusted. The customer's messages themselves do not go.
func nightBrief(subject string, a db.GetWorkPreAnalysisRow) string {
	m := ai.NewMasker()
	brief := map[string]any{
		"subject":    ai.MarkUntrusted(ai.SourceChatMessage, m.Mask(subject)),
		"summary":    ai.MarkUntrusted(ai.SourceChatMessage, m.Mask(a.Summary)),
		"acceptance": untrustedList(m, a.Acceptance),
		"questions":  untrustedList(m, a.Questions),
		"paths":      a.Files,
	}
	raw, _ := json.MarshalIndent(brief, "", "  ")
	return string(raw)
}

func untrustedList(m *ai.Masker, items []string) []ai.Untrusted {
	out := make([]ai.Untrusted, 0, len(items))
	for _, it := range items {
		out = append(out, ai.MarkUntrusted(ai.SourceChatMessage, m.Mask(it)))
	}
	return out
}

func nightPullRequestBody(out NightOutcome, a db.GetWorkPreAnalysisRow) string {
	var b strings.Builder
	b.WriteString("Draft opened by the ClickFix night agent. Nothing is merged or deployed: a developer reviews it.\n\n## Summary\n\n")
	b.WriteString(cutRunes(out.Summary, maxNightText))
	b.WriteString("\n\n## Tests\n\n")
	if strings.TrimSpace(out.Tests) == "" {
		b.WriteString("No tests were run.")
	} else {
		b.WriteString(cutRunes(out.Tests, maxNightText))
	}
	if len(a.Acceptance) > 0 {
		b.WriteString("\n\n## Acceptance criteria (pre-analysis)\n")
		for _, it := range a.Acceptance {
			b.WriteString("\n- " + oneLine(maskAll(it)))
		}
	}
	if out.Preview != "" {
		b.WriteString("\n\n## Preview\n\n" + out.Preview)
	}
	b.WriteString("\n")
	return b.String()
}

// nightComment is the comment the run leaves on a task.
func nightComment(run db.WorkNightAgentRun) string {
	var b strings.Builder
	if run.Status == model.NightAgentSucceeded {
		b.WriteString("Gece ajanı taslak PR açtı (birleştirilmedi, incelemeniz bekleniyor): " + run.PullRequestUrl)
		if run.PreviewUrl != "" {
			b.WriteString("\nÖnizleme: " + run.PreviewUrl)
		}
		if s := strings.TrimSpace(run.Summary); s != "" {
			b.WriteString("\n\nDeğişiklik özeti:\n" + s)
		}
		if t := strings.TrimSpace(run.Tests); t != "" {
			b.WriteString("\n\nTestler:\n" + t)
		}
		return b.String()
	}
	b.WriteString("Gece ajanı bu talep için değişiklik yapamadı. Neden: " + run.Reason)
	if s := strings.TrimSpace(run.Summary); s != "" {
		b.WriteString("\n\n" + s)
	}
	return b.String()
}

var piiToken = regexp.MustCompile(`\[PII_([A-Z_]+?)_[a-z]+_\d+\]`)

// maskAll masks every personal detail for text that leaves ClickFix in the
// customer's repository (a pull request): [EMAIL], [PHONE] and the like.
func maskAll(text string) string {
	return piiToken.ReplaceAllString(ai.NewMasker().Mask(text), "[$1]")
}

func httpsURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "https://") || len(raw) > 500 || strings.ContainsAny(raw, " \n\r\t") {
		return ""
	}
	return raw
}

func newCallbackToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
