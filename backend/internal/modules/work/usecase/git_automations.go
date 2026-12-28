package usecase

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	automodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/automation/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/gitdriver"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
)

// The external events of a git repository that rules can wait for (TMS-56).
const (
	GitBranchCreated     = "branch.created"
	GitPullRequestOpened = "pull_request.opened"
	GitPullRequestMerged = "pull_request.merged"
)

// gitEvent is what a changed link means to the rules; empty when nothing.
// before is the state the link had, and found whether there was one.
func gitEvent(kind, before string, found bool, state string) string {
	switch {
	case kind == gitdriver.KindBranch && !found && state == "open":
		return GitBranchCreated
	case kind == gitdriver.KindPullRequest && state == "open" && before != "open":
		return GitPullRequestOpened
	case kind == gitdriver.KindPullRequest && state == "merged" && before != "merged":
		return GitPullRequestMerged
	}
	return ""
}

// gitRule is one of the rules a project starts with: on event, unless the task
// is already in one of the skip categories, set the status of category.
type gitRule struct {
	name, event, category string
	only                  string
	skip                  []string
}

var gitRules = []gitRule{
	{name: "Git: dal açılınca", event: GitBranchCreated, category: model.CategoryInProgress, only: model.CategoryTodo},
	{name: "Git: PR açılınca", event: GitPullRequestOpened, category: model.CategoryInReview,
		skip: []string{model.CategoryInReview, model.CategoryDone, model.CategoryCancelled}},
	{name: "Git: PR birleşince", event: GitPullRequestMerged, category: model.CategoryDone,
		skip: []string{model.CategoryDone, model.CategoryCancelled}},
}

// addGitRules gives a project the three rules when its first repository is
// linked. They are ordinary rules, changed and removed on the Automation tab.
// A project that has a rule for external events keeps what it has, and who may
// not manage the project cannot own rules, so none are added.
func (s *Git) addGitRules(ctx context.Context, q *db.Queries, org, user int64, p db.WorkProject) error {
	manages, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanManage, object(p.ID))
	if err != nil || !manages {
		return err
	}
	project, department := int8Of(p.ID), int8Of(p.OwnerDepartmentID)
	existing, err := q.ListWorkAutomations(ctx, db.ListWorkAutomationsParams{OrganizationID: org, WorkDepartmentID: department, WorkProjectID: project})
	if err != nil {
		return err
	}
	if slices.ContainsFunc(existing, func(r db.ListWorkAutomationsRow) bool {
		return r.AutomationRule.TriggerEvent == model.TriggerExternal
	}) {
		return nil
	}
	sets, rows, err := effectiveSets(ctx, q, org, department, project)
	if err != nil {
		return err
	}
	statuses := itemsOf(sets, rows, model.ConfigStatus)
	for _, r := range gitRules {
		i := slices.IndexFunc(statuses, func(it db.WorkConfigItem) bool { return it.Category.String == r.category })
		if i < 0 { // the project has no such status
			continue
		}
		all := []automodel.Condition{{Field: "external.name", Operator: "eq", Value: r.event}}
		if r.only != "" {
			all = append(all, automodel.Condition{Field: "status_category", Operator: "eq", Value: r.only})
		}
		for _, c := range r.skip {
			all = append(all, automodel.Condition{Field: "status_category", Operator: "neq", Value: c})
		}
		conditions, err := json.Marshal(automodel.Condition{All: all})
		if err != nil {
			return err
		}
		actions, err := json.Marshal([]automodel.Action{{Type: model.ActionSetStatus, Value: statuses[i].Name}})
		if err != nil {
			return err
		}
		rule, err := q.CreateWorkAutomation(ctx, db.CreateWorkAutomationParams{
			OrganizationID: org, CreatedBy: user, Name: r.name, TriggerEvent: model.TriggerExternal,
			Conditions: conditions, Actions: actions, Enabled: true, WorkProjectID: project,
		})
		if err != nil {
			return err
		}
		if err := record(ctx, q, user, rule, "created", events.WorkAutomationCreated); err != nil {
			return err
		}
	}
	return nil
}
