package usecase

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	aimodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/model"
	aiusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	// aiKind is the changed field of the AI setting of a project.
	aiKind = "ai_enabled"
	// aiSettingsKind is the changed field of the settings of the organization.
	aiSettingsKind = "ai"
)

var aiProviders = []string{ai.ProviderAnthropic, ai.ProviderOpenAI}

// AIEngine runs AI calls under the policy, plan and budget of the
// organization. *aiusecase.Service satisfies it.
type AIEngine interface {
	RunAgent(ctx context.Context, org, actor int64, in aimodel.RunInput, options aiusecase.AgentOptions) (aiusecase.RunResult, error)
	Availability(ctx context.Context, org int64) (aiusecase.Availability, error)
	Approved(task string, providers []string) bool
}

// AI is the only way work management data reaches an AI provider (TMS-72).
type AI struct {
	projects *Projects
	engine   AIEngine
}

// NewAI builds the use case.
func NewAI(projects *Projects, engine AIEngine) *AI { return &AI{projects: projects, engine: engine} }

func aiSettings(ctx context.Context, q *db.Queries, org int64) (db.WorkAiSetting, error) {
	row, err := q.GetWorkAISettings(ctx, org)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.WorkAiSetting{OrganizationID: org, Enabled: true, Providers: []string{}}, nil
	}
	return row, err
}

func toAISettings(row db.WorkAiSetting, manage bool) model.AISettings {
	return model.AISettings{
		Enabled: row.Enabled, CustomerData: row.CustomerData, Providers: row.Providers,
		KnownProviders: aiProviders, CanManage: manage,
	}
}

// Settings returns what the organization allows. Every user of the module may
// read it.
func (s *AI) Settings(ctx context.Context, org orgctx.Scope) (model.AISettings, error) {
	row, err := aiSettings(ctx, s.projects.q, org.ID)
	return toAISettings(row, org.Has(rbac.PermTenantWorkAdmin)), err
}

// SaveSettings replaces the settings; it needs tenant.work.admin. The bool
// tells whether anything changed.
func (s *AI) SaveSettings(ctx context.Context, org orgctx.Scope, user int64, in model.AISettingsInput) (model.AISettings, bool, error) {
	if !org.Has(rbac.PermTenantWorkAdmin) {
		return model.AISettings{}, false, model.ErrForbidden
	}
	switch {
	case in.Enabled == nil:
		return model.AISettings{}, false, invalid("enabled", "required", "enabled is required")
	case in.CustomerData == nil:
		return model.AISettings{}, false, invalid("customer_data", "required", "customer_data is required")
	case in.Providers == nil:
		return model.AISettings{}, false, invalid("providers", "required", "providers is required")
	}
	providers := []string{}
	for _, p := range aiProviders {
		if slices.Contains(*in.Providers, p) {
			providers = append(providers, p)
		}
	}
	for _, p := range *in.Providers {
		if !slices.Contains(aiProviders, p) {
			return model.AISettings{}, false, invalid("providers", "invalid", "one of "+strings.Join(aiProviders, ", "))
		}
	}
	var row db.WorkAiSetting
	changed := false
	err := s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := q.LockWorkConfig(ctx, org.ID); err != nil {
			return err
		}
		var err error
		if row, err = aiSettings(ctx, q, org.ID); err != nil {
			return err
		}
		if row.Enabled == *in.Enabled && row.CustomerData == *in.CustomerData && slices.Equal(row.Providers, providers) {
			return nil
		}
		changed = true
		if row, err = q.SaveWorkAISettings(ctx, db.SaveWorkAISettingsParams{
			OrganizationID: org.ID, Enabled: *in.Enabled, CustomerData: *in.CustomerData, Providers: providers,
		}); err != nil {
			return err
		}
		ev, err := events.NewDomain(events.WorkConfigUpdated, org.ID, events.WorkPayload{EntityUUID: org.UUID, ChangedFields: []string{aiSettingsKind}})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity(authz.TypeOrganization, &org.ID, &org.UUID).WithActor(user)); err != nil {
			return err
		}
		return audit.Append(ctx, q, org.ID, audit.Entry{
			Actor: audit.User(user), Action: model.ConfigResource + ".updated", Resource: model.ConfigResource, ResourceUUID: org.UUID,
			Payload: map[string]any{
				"scope": authz.TypeOrganization, "kind": aiSettingsKind,
				"enabled": row.Enabled, "customer_data": row.CustomerData, "providers": row.Providers,
			},
		})
	})
	return toAISettings(row, true), changed, err
}

// allowed returns the settings when the organization and the project let AI
// see internal text of the project.
func (s *AI) allowed(ctx context.Context, org, project int64) (db.WorkAiSetting, error) {
	set, err := s.allowedInOrganization(ctx, org)
	if err != nil {
		return set, err
	}
	open, err := s.projects.q.WorkProjectAIEnabled(ctx, db.WorkProjectAIEnabledParams{OrganizationID: org, ID: project})
	if errors.Is(err, pgx.ErrNoRows) {
		return set, model.ErrProjectNotFound
	}
	if err == nil && !open {
		err = model.ErrAIProjectDisabled
	}
	return set, err
}

// allowedInOrganization returns the settings when the organization lets AI see
// internal text at all.
func (s *AI) allowedInOrganization(ctx context.Context, org int64) (db.WorkAiSetting, error) {
	set, err := aiSettings(ctx, s.projects.q, org)
	if err == nil && !set.Enabled {
		err = model.ErrAIDisabled
	}
	return set, err
}

// Availability tells whether AI works on a project the caller may see. reason
// is the error code of AI in general; the other errors are returned as they
// are. It looks at the provider of reply; triage and complex may have another
// one. That, credits and daily limits only show when a call runs.
func (s *AI) Availability(ctx context.Context, org, user int64, id uuid.UUID) (reason string, customerData bool, err error) {
	p, err := s.projects.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return "", false, err
	}
	a, err := s.engine.Availability(ctx, org)
	if err != nil || !a.Available {
		return a.Reason, false, err
	}
	set, err := s.allowed(ctx, org, p.ID)
	if err == nil && !s.engine.Approved("reply", set.Providers) {
		err = ai.ErrProviderNotApproved
	}
	return "", err == nil && set.CustomerData, err
}

// AICall is one question to a model.
type AICall struct {
	// Task picks the model: triage, reply or complex.
	Task string
	// Content says whose text Input is; required.
	Content model.AIContent
	// Input is data. Instructions are ours and are not masked, so nothing
	// from a task or a customer belongs there.
	Input, Instructions string
	Schema              map[string]any
	Locale              string
	MaxTokens           int64
}

// Run asks a model. The caller has already checked that the user may see what
// Input was made of; Run decides whether it may leave. Rules are read right
// before the call. Personal data is always masked, only approved providers are
// used, and neither the input nor the answer is kept in the AI run log, which
// people without access to the project can read.
func (s *AI) Run(ctx context.Context, org, user, project int64, in AICall) (aiusecase.RunResult, error) {
	if in.Content != model.AIContentInternal && in.Content != model.AIContentCustomer {
		return aiusecase.RunResult{}, errors.New("work: AI call without its kind of content")
	}
	set, err := s.allowed(ctx, org, project)
	if err != nil {
		return aiusecase.RunResult{}, err
	}
	if in.Content == model.AIContentCustomer && !set.CustomerData {
		return aiusecase.RunResult{}, model.ErrAICustomerData
	}
	return s.run(ctx, org, user, set, in)
}

// RunInOrganization is Run for text that belongs to no project, such as the
// channel of a department (TMS-73). It takes internal text only. Text of a
// project never goes this way: the setting of the project would not count.
func (s *AI) RunInOrganization(ctx context.Context, org, user int64, in AICall) (aiusecase.RunResult, error) {
	if in.Content != model.AIContentInternal {
		return aiusecase.RunResult{}, errors.New("work: AI call without a project takes internal text only")
	}
	set, err := s.allowedInOrganization(ctx, org)
	if err != nil {
		return aiusecase.RunResult{}, err
	}
	return s.run(ctx, org, user, set, in)
}

func (s *AI) run(ctx context.Context, org, user int64, set db.WorkAiSetting, in AICall) (aiusecase.RunResult, error) {
	return s.engine.RunAgent(ctx, org, user,
		aimodel.RunInput{Task: in.Task, Input: in.Input, Locale: in.Locale, MaxTokens: in.MaxTokens},
		aiusecase.AgentOptions{Instructions: in.Instructions, Schema: in.Schema, Providers: approved(set), ForceMask: true, OmitContent: true})
}

// approved is never nil: that would lift the restriction.
func approved(set db.WorkAiSetting) []string { return append([]string{}, set.Providers...) }
