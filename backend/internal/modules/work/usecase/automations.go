package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	automodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/automation/model"
	engine "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/automation/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	maxAutomations       = 50 // per scope
	maxAutomationName    = 120
	maxAutomationActions = 10
	maxAutomationText    = 2000
	maxAutomationRuns    = 20
)

// Automations is the use case of automation rules on tasks (TMS-28). Rules are
// those of the automation module with a project or department as their scope;
// conditions, executions and loop protection are its own.
type Automations struct {
	projects *Projects
	tasks    *Tasks
}

// NewAutomations builds the use case.
func NewAutomations(tasks *Tasks) *Automations {
	return &Automations{projects: tasks.projects, tasks: tasks}
}

// automationScope is where a rule belongs. department and project are the
// columns of the rule; owner is the owner department of a project.
type automationScope struct {
	object                     authz.Object
	uuid                       uuid.UUID
	department, project, owner pgtype.Int8
}

// scope resolves a project or department the user manages. Unlike the settings
// of tasks, tenant.work.admin is not enough: a rule acts with the rights of its
// owner, and that permission gives none on tasks.
func (s *Automations) scope(ctx context.Context, org, user int64, typ string, id uuid.UUID) (automationScope, error) {
	switch typ {
	case authz.TypeProject:
		p, err := s.projects.load(ctx, org, user, id, authz.CanManage)
		return automationScope{object: object(p.ID), uuid: p.Uuid, project: int8Of(p.ID), owner: int8Of(p.OwnerDepartmentID)}, err
	case authz.TypeDepartment:
		d, err := s.projects.q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return automationScope{}, model.ErrScopeNotFound
		}
		if err != nil {
			return automationScope{}, err
		}
		out := automationScope{object: authz.Object{Type: authz.TypeDepartment, ID: d.ID}, uuid: d.Uuid, department: int8Of(d.ID)}
		ok, err := s.manages(ctx, org, user, out.object)
		if err == nil && !ok {
			err = model.ErrForbidden
		}
		return out, err
	default:
		return automationScope{}, model.ErrScopeNotFound
	}
}

func ruleObject(r db.AutomationRule) authz.Object {
	if r.WorkProjectID.Valid {
		return object(r.WorkProjectID.Int64)
	}
	return authz.Object{Type: authz.TypeDepartment, ID: r.WorkDepartmentID.Int64}
}

// manages reports whether the user uses the module and manages the object.
func (s *Automations) manages(ctx context.Context, org, user int64, o authz.Object) (bool, error) {
	ok, err := s.projects.q.UserUsesWork(ctx, db.UserUsesWorkParams{OrganizationID: org, UserID: user})
	if err != nil || !ok {
		return false, err
	}
	return s.projects.check.Check(ctx, org, authz.User(user), authz.CanManage, o)
}

// List returns the rules of a scope to those who manage it. A project also
// shows the rules of its owner department, which count for it.
func (s *Automations) List(ctx context.Context, org, user int64, typ string, id uuid.UUID) ([]model.Automation, error) {
	scope, err := s.scope(ctx, org, user, typ, id)
	if err != nil {
		return nil, err
	}
	department := scope.department
	if scope.owner.Valid {
		department = scope.owner
	}
	rows, err := s.projects.q.ListWorkAutomations(ctx, db.ListWorkAutomationsParams{OrganizationID: org, WorkDepartmentID: department, WorkProjectID: scope.project})
	if err != nil {
		return nil, err
	}
	out := make([]model.Automation, 0, len(rows))
	for _, r := range rows {
		a, err := s.toAutomation(ctx, user, r)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, s.namePeople(ctx, org, out)
}

// namePeople fills in the people of rules.
func (s *Automations) namePeople(ctx context.Context, org int64, rules []model.Automation) error {
	ids := make([][]uuid.UUID, len(rules))
	for i, r := range rules {
		for _, a := range r.Actions {
			if a.TargetUUID != uuid.Nil {
				ids[i] = append(ids[i], a.TargetUUID)
			}
		}
		ids[i] = assignees(ids[i], r.Conditions)
	}
	people, err := s.projects.q.ListWorkAutomationPeople(ctx, db.ListWorkAutomationPeopleParams{OrganizationID: org, UserUuids: slices.Concat(ids...)})
	if err != nil {
		return err
	}
	for i := range rules {
		rules[i].People = []model.UserRef{}
		for _, p := range people {
			if slices.Contains(ids[i], p.Uuid) {
				rules[i].People = append(rules[i].People, model.UserRef{UUID: p.Uuid, Name: p.Name, Surname: p.Surname})
			}
		}
	}
	return nil
}

// assignees adds the people that conditions compare the assignee with.
func assignees(ids []uuid.UUID, c automodel.Condition) []uuid.UUID {
	for _, child := range slices.Concat(c.All, c.Any) {
		ids = assignees(ids, child)
	}
	if text, ok := c.Value.(string); ok && c.Field == "assignee" {
		if id, err := uuid.Parse(text); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

func (s *Automations) toAutomation(ctx context.Context, user int64, r db.ListWorkAutomationsRow) (model.Automation, error) {
	rule := r.AutomationRule
	out := model.Automation{
		UUID: rule.Uuid, Name: rule.Name, Trigger: rule.TriggerEvent, Enabled: rule.Enabled, UpdatedAt: rule.UpdatedAt.Time,
		Owner: model.UserRef{UUID: r.OwnerUuid, Name: r.OwnerName, Surname: r.OwnerSurname},
		Scope: model.AutomationScope{Type: authz.TypeDepartment, UUID: r.DepartmentUuid.Bytes, Name: r.DepartmentName.String},
	}
	if rule.WorkProjectID.Valid {
		out.Scope = model.AutomationScope{Type: authz.TypeProject, UUID: r.ProjectUuid.Bytes, Name: r.ProjectName.String}
	}
	var err error
	if out.Conditions, out.Actions, err = engine.DecodeRule(rule); err != nil {
		return out, err
	}
	if out.CanEdit, err = s.manages(ctx, rule.OrganizationID, user, ruleObject(rule)); err != nil {
		return out, err
	}
	runs, err := s.manages(ctx, rule.OrganizationID, rule.CreatedBy, ruleObject(rule))
	out.Paused = !runs
	return out, err
}

// load returns a rule whose scope the user manages.
func (s *Automations) load(ctx context.Context, org, user int64, id uuid.UUID) (db.AutomationRule, error) {
	r, err := s.projects.q.GetWorkAutomation(ctx, db.GetWorkAutomationParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, model.ErrAutomationNotFound
	}
	if err != nil {
		return r, err
	}
	ok, err := s.manages(ctx, org, user, ruleObject(r))
	if err == nil && !ok {
		err = model.ErrAutomationNotFound
	}
	return r, err
}

// ruleScope is the scope of a stored rule.
func (s *Automations) ruleScope(ctx context.Context, r db.AutomationRule) (automationScope, error) {
	out := automationScope{object: ruleObject(r), department: r.WorkDepartmentID, project: r.WorkProjectID}
	if !r.WorkProjectID.Valid {
		return out, nil
	}
	p, err := s.projects.q.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: r.OrganizationID, ID: r.WorkProjectID.Int64})
	out.uuid, out.owner = p.Uuid, int8Of(p.OwnerDepartmentID)
	return out, err
}

// Create adds a rule, which acts for the user.
func (s *Automations) Create(ctx context.Context, org, user int64, typ string, id uuid.UUID, in model.AutomationInput) (model.Automation, error) {
	scope, err := s.scope(ctx, org, user, typ, id)
	if err != nil {
		return model.Automation{}, err
	}
	conditions, actions, err := s.validate(ctx, org, scope, &in)
	if err != nil {
		return model.Automation{}, err
	}
	var rule db.AutomationRule
	err = s.write(ctx, org, scope, func(q *db.Queries) error {
		n, err := q.CountWorkAutomations(ctx, db.CountWorkAutomationsParams{OrganizationID: org, WorkDepartmentID: scope.department, WorkProjectID: scope.project})
		if err != nil {
			return err
		}
		if n >= maxAutomations {
			return invalid("name", "too_many", fmt.Sprintf("at most %d automations", maxAutomations))
		}
		rule, err = q.CreateWorkAutomation(ctx, db.CreateWorkAutomationParams{
			OrganizationID: org, CreatedBy: user, Name: in.Name, TriggerEvent: in.Trigger, Conditions: conditions, Actions: actions, Enabled: in.Enabled,
			WorkDepartmentID: scope.department, WorkProjectID: scope.project,
		})
		if err != nil {
			return err
		}
		return record(ctx, q, user, rule, "created", events.WorkAutomationCreated)
	})
	if err != nil {
		return model.Automation{}, err
	}
	return s.read(ctx, user, rule)
}

// Update replaces a rule. From now on it acts for the user.
func (s *Automations) Update(ctx context.Context, org, user int64, id uuid.UUID, in model.AutomationInput) (model.Automation, error) {
	rule, err := s.load(ctx, org, user, id)
	if err != nil {
		return model.Automation{}, err
	}
	scope, err := s.ruleScope(ctx, rule)
	if err != nil {
		return model.Automation{}, err
	}
	conditions, actions, err := s.validate(ctx, org, scope, &in)
	if err != nil {
		return model.Automation{}, err
	}
	err = s.change(ctx, user, rule, scope, "updated", events.WorkAutomationUpdated, func(q *db.Queries) (int64, error) {
		return q.UpdateWorkAutomation(ctx, db.UpdateWorkAutomationParams{
			OrganizationID: org, ID: rule.ID, CreatedBy: user, Name: in.Name, TriggerEvent: in.Trigger, Conditions: conditions, Actions: actions, Enabled: in.Enabled,
		})
	})
	if err != nil {
		return model.Automation{}, err
	}
	return s.read(ctx, user, rule)
}

// Switch turns a rule on or off and leaves its owner. It reports a change.
// The rule is not checked again: one whose label is gone can still be turned off.
func (s *Automations) Switch(ctx context.Context, org, user int64, id uuid.UUID, in model.AutomationSwitch) (model.Automation, bool, error) {
	if in.Enabled == nil {
		return model.Automation{}, false, invalid("enabled", "required", "enabled is required")
	}
	rule, err := s.load(ctx, org, user, id)
	if err != nil {
		return model.Automation{}, false, err
	}
	changed := rule.Enabled != *in.Enabled
	if changed {
		scope, err := s.ruleScope(ctx, rule)
		if err != nil {
			return model.Automation{}, false, err
		}
		err = s.change(ctx, user, rule, scope, "updated", events.WorkAutomationUpdated, func(q *db.Queries) (int64, error) {
			return q.SetWorkAutomationEnabled(ctx, db.SetWorkAutomationEnabledParams{OrganizationID: org, ID: rule.ID, Enabled: *in.Enabled})
		})
		if err != nil {
			return model.Automation{}, false, err
		}
	}
	out, err := s.read(ctx, user, rule)
	return out, changed, err
}

// Delete removes a rule and its runs, and returns the type of its scope.
func (s *Automations) Delete(ctx context.Context, org, user int64, id uuid.UUID) (string, error) {
	rule, err := s.load(ctx, org, user, id)
	if err != nil {
		return "", err
	}
	scope, err := s.ruleScope(ctx, rule)
	if err != nil {
		return "", err
	}
	typ := ruleObject(rule).Type
	return typ, s.change(ctx, user, rule, scope, "deleted", events.WorkAutomationDeleted, func(q *db.Queries) (int64, error) {
		return q.DeleteWorkAutomation(ctx, db.DeleteWorkAutomationParams{OrganizationID: org, ID: rule.ID})
	})
}

// write locks the scope: a project must be open, and two people cannot pass
// the limit together.
func (s *Automations) write(ctx context.Context, org int64, scope automationScope, fn func(q *db.Queries) error) error {
	return s.projects.withTx(ctx, func(q *db.Queries) error {
		if scope.project.Valid {
			if _, err := lockOpen(ctx, q, org, scope.project.Int64); err != nil {
				return err
			}
		} else if err := q.LockWorkConfig(ctx, org); err != nil {
			return err
		}
		return fn(q)
	})
}

func (s *Automations) change(ctx context.Context, user int64, rule db.AutomationRule, scope automationScope, action, event string, fn func(q *db.Queries) (int64, error)) error {
	return s.write(ctx, rule.OrganizationID, scope, func(q *db.Queries) error {
		n, err := fn(q)
		if err != nil {
			return err
		}
		if n == 0 { // deleted meanwhile
			return model.ErrAutomationNotFound
		}
		return record(ctx, q, user, rule, action, event)
	})
}

// record writes the event and the audit entry of a change. The name of a rule
// is free text and stays out of both.
func record(ctx context.Context, q *db.Queries, user int64, rule db.AutomationRule, action, event string) error {
	ev, err := events.NewDomain(event, rule.OrganizationID, events.WorkPayload{EntityUUID: rule.Uuid})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_automation", &rule.ID, &rule.Uuid).WithActor(user)); err != nil {
		return err
	}
	return audit.Append(ctx, q, rule.OrganizationID, audit.Entry{
		Actor: audit.User(user), Action: model.AutomationResource + "." + action, Resource: model.AutomationResource, ResourceUUID: rule.Uuid,
		Payload: map[string]any{"scope": ruleObject(rule).Type},
	})
}

func (s *Automations) read(ctx context.Context, user int64, rule db.AutomationRule) (model.Automation, error) {
	rows, err := s.projects.q.ListWorkAutomations(ctx, db.ListWorkAutomationsParams{OrganizationID: rule.OrganizationID, WorkDepartmentID: rule.WorkDepartmentID, WorkProjectID: rule.WorkProjectID})
	if err != nil {
		return model.Automation{}, err
	}
	i := slices.IndexFunc(rows, func(r db.ListWorkAutomationsRow) bool { return r.AutomationRule.ID == rule.ID })
	if i < 0 {
		return model.Automation{}, model.ErrAutomationNotFound
	}
	out, err := s.toAutomation(ctx, user, rows[i])
	if err != nil {
		return out, err
	}
	one := []model.Automation{out}
	err = s.namePeople(ctx, rule.OrganizationID, one)
	return one[0], err
}

// validate checks the input, cleans it and returns what is stored.
func (s *Automations) validate(ctx context.Context, org int64, scope automationScope, in *model.AutomationInput) (conditions, actions []byte, err error) {
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n == 0 || n > maxAutomationName {
		return nil, nil, invalid("name", "invalid", fmt.Sprintf("1-%d characters", maxAutomationName))
	}
	if !slices.Contains(model.AutomationTriggers, in.Trigger) {
		return nil, nil, invalid("trigger", "unknown", "one of "+strings.Join(model.AutomationTriggers, ", "))
	}
	if err := engine.ValidateConditions(in.Conditions, model.AutomationFields); err != nil {
		return nil, nil, invalid("conditions", "invalid", err.Error())
	}
	if len(in.Actions) == 0 || len(in.Actions) > maxAutomationActions {
		return nil, nil, invalid("actions", "invalid", fmt.Sprintf("1-%d actions", maxAutomationActions))
	}
	department := scope.department
	if scope.project.Valid {
		department = scope.owner
	}
	sets, rows, err := effectiveSets(ctx, s.projects.q, org, department, scope.project)
	if err != nil {
		return nil, nil, err
	}
	for i := range in.Actions {
		a := &in.Actions[i]
		field := fmt.Sprintf("actions.%d", i)
		switch a.Type {
		case model.ActionSetStatus, model.ActionSetPriority, model.ActionAddLabel, model.ActionRemoveLabel:
			if _, ok := findItem(itemsOf(sets, rows, itemKind(a.Type)), a.Value); !ok {
				return nil, nil, invalid(field, "not_found", "there is no such "+itemKind(a.Type)+" here")
			}
			*a = automodel.Action{Type: a.Type, Value: a.Value}
		case model.ActionAssign, model.ActionNotify, model.ActionAddComment:
			next := automodel.Action{Type: a.Type}
			if a.Type != model.ActionAssign {
				next.Content = strings.TrimSpace(a.Content)
				if n := utf8.RuneCountInString(next.Content); n == 0 || n > maxAutomationText {
					return nil, nil, invalid(field, "invalid", fmt.Sprintf("a text of 1-%d characters", maxAutomationText))
				}
			}
			if a.Type != model.ActionAddComment {
				if err := s.person(ctx, org, scope, a.TargetUUID, field); err != nil {
					return nil, nil, err
				}
				next.TargetUUID = a.TargetUUID
			}
			*a = next
		default:
			return nil, nil, invalid(field, "unknown", "unknown action")
		}
	}
	if conditions, err = json.Marshal(in.Conditions); err != nil {
		return nil, nil, err
	}
	actions, err = json.Marshal(in.Actions)
	return conditions, actions, err
}

// person checks that a rule may name somebody: a member, who for a rule of a
// project can also see it. For a department that depends on the task.
func (s *Automations) person(ctx context.Context, org int64, scope automationScope, id uuid.UUID, field string) error {
	denied := invalid(field, "no_access", "choose a person who can see the tasks")
	user, err := s.projects.q.GetOrganizationMemberUserID(ctx, db.GetOrganizationMemberUserIDParams{OrganizationID: org, UserUuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return denied
	}
	if err != nil || !scope.project.Valid {
		return err
	}
	ok, err := seesAny(ctx, s.projects.check, org, user, scope.object)
	if err == nil && !ok {
		err = denied
	}
	return err
}

// itemKind is the list the value of an action comes from.
func itemKind(action string) string {
	switch action {
	case model.ActionSetStatus:
		return model.ConfigStatus
	case model.ActionSetPriority:
		return model.ConfigPriority
	default:
		return model.ConfigLabel
	}
}

func findItem(items []db.WorkConfigItem, name string) (uuid.UUID, bool) {
	i := slices.IndexFunc(items, func(it db.WorkConfigItem) bool { return it.Name == name })
	if i < 0 {
		return uuid.Nil, false
	}
	return items[i].Uuid, true
}

// Runs returns the last times a rule matched. Tasks the caller may not see, of
// a private project for example, are not named.
func (s *Automations) Runs(ctx context.Context, org, user int64, id uuid.UUID) ([]model.AutomationRun, error) {
	rule, err := s.load(ctx, org, user, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.projects.q.ListWorkAutomationRuns(ctx, db.ListWorkAutomationRunsParams{OrganizationID: org, RuleID: rule.ID, LimitCount: maxAutomationRuns})
	if err != nil {
		return nil, err
	}
	out := make([]model.AutomationRun, 0, len(rows))
	for _, r := range rows {
		run := model.AutomationRun{UUID: r.Uuid, Status: r.Status, Error: r.Error, CreatedAt: r.CreatedAt.Time}
		if run.Error != "" && !slices.Contains(runErrors, run.Error) {
			run.Error = model.RunInternal
		}
		if !r.WorkTask.DeletedAt.Valid {
			ok, err := seesAny(ctx, s.projects.check, org, user, taskObjects(r.WorkTask)...)
			if err != nil {
				return nil, err
			}
			if ok {
				run.Task = &model.TaskRef{UUID: r.WorkTask.Uuid, Code: taskCode(r.ProjectKey, r.WorkTask.Number), Title: r.WorkTask.Title}
			}
		}
		out = append(out, run)
	}
	return out, nil
}
