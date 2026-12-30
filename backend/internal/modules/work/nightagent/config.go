package nightagent

import (
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	githubusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/integrations/github/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	workusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
)

// Runners are the runners the platform turned on with environment variables.
// WORK_NIGHT_AGENT=true turns the agent on at all; without it every project
// reads platform_off and nothing runs. Managed Agents needs ANTHROPIC_API_KEY,
// WORK_NIGHT_AGENT_ID and WORK_NIGHT_ENVIRONMENT_ID; GitHub Actions needs
// WORK_NIGHT_AGENT_CALLBACK_URL, the public API base its workflow reports to.
func Runners(github *githubusecase.Service) map[string]workusecase.NightRunner {
	out := map[string]workusecase.NightRunner{}
	if github == nil || strings.TrimSpace(os.Getenv("WORK_NIGHT_AGENT")) != "true" {
		return out
	}
	key := strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
	agent, env := strings.TrimSpace(os.Getenv("WORK_NIGHT_AGENT_ID")), strings.TrimSpace(os.Getenv("WORK_NIGHT_ENVIRONMENT_ID"))
	if key != "" && agent != "" && env != "" {
		out[model.NightRunnerManaged] = Managed{Client: anthropic.NewClient(option.WithAPIKey(key)), AgentID: agent, EnvironmentID: env, Access: github}
	}
	if CallbackURL() != "" {
		out[model.NightRunnerActions] = Actions{GitHub: github}
	}
	return out
}

// CallbackURL is WORK_NIGHT_AGENT_CALLBACK_URL without a trailing slash.
func CallbackURL() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("WORK_NIGHT_AGENT_CALLBACK_URL")), "/")
}

// New builds the agent with the runners of the environment.
func New(projects *workusecase.Projects, ai *workusecase.AI, github *githubusecase.Service, module *workusecase.Service) *workusecase.NightAgents {
	var gh workusecase.NightGitHub
	if github != nil {
		gh = github
	}
	return workusecase.NewNightAgents(projects, ai, gh, Runners(github), module, CallbackURL())
}
