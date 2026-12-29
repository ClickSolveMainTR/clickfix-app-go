package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	automodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/automation/model"
	engine "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/automation/usecase"
	notifmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/eventdispatch"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// AutomationConsumerName is the durable outbox consumer of automation rules.
const AutomationConsumerName = "work.automations"

// Notifier sends the notifications of rules (the notifications service).
type Notifier interface {
	Enqueue(ctx context.Context, in notifmodel.EnqueueInput) ([]notifmodel.Notification, error)
}

// AutomationRunner runs the rules that task events trigger (TMS-28).
type AutomationRunner struct {
	*Automations
	module *Service
	notify Notifier
}

// NewAutomationRunner builds the runner. With the module off nothing runs.
func NewAutomationRunner(rules *Automations, module *Service, notify Notifier) *AutomationRunner {
	return &AutomationRunner{Automations: rules, module: module, notify: notify}
}

// Consumer listens to the outbox. It is detached: every action is a change of
// its own, and a repeated event goes on where it stopped.
func (s *AutomationRunner) Consumer() eventdispatch.Consumer {
	return eventdispatch.Consumer{
		Name:     AutomationConsumerName,
		Events:   []string{events.WorkTaskCreated, events.WorkTaskUpdated, events.WorkTaskExternal},
		Detached: true,
		Handle:   s.Handle,
	}
}

// ExternalTaskEvent tells the rules that something happened to a task outside
// of the module, a merged pull request for example. Integrations call it in the
// transaction of their own record. The caller makes sure that the task belongs
// to a project the integration is connected to.
func ExternalTaskEvent(ctx context.Context, q *db.Queries, t db.WorkTask, source, name string) error {
	ev, err := events.NewDomain(events.WorkTaskExternal, t.OrganizationID, events.WorkExternalPayload{EntityUUID: t.Uuid, Source: source, Name: name})
	if err != nil {
		return err
	}
	return outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_task", &t.ID, &t.Uuid))
}

// taskEvent is what an event says that the task itself does not.
type taskEvent struct {
	task         uuid.UUID
	added        []uuid.UUID
	changed      []string
	source, name string
}

// triggers returns the triggers of an event.
func (e taskEvent) triggers(event string, assigned bool) []string {
	if event == events.WorkTaskExternal {
		return []string{model.TriggerExternal}
	}
	created := event == events.WorkTaskCreated
	out := []string{model.TriggerTaskUpdated}
	if created {
		out = []string{model.TriggerTaskCreated}
	}
	has := func(field string) bool { return slices.Contains(e.changed, field) }
	for _, t := range []struct {
		name  string
		fires bool
	}{
		{model.TriggerStatusChanged, has("status")},
		{model.TriggerLabelAdded, len(e.added) > 0},
		{model.TriggerPriorityChanged, has("priority")},
		{model.TriggerAssigneeChanged, has("assignee") || created && assigned},
		{model.TriggerDatesChanged, has("start_date") || has("due_date")},
	} {
		if t.fires {
			out = append(out, t.name)
		}
	}
	return out
}

func readTaskEvent(ev events.Event) (taskEvent, error) {
	if ev.Name == events.WorkTaskExternal {
		p, err := events.DecodePayload[events.WorkExternalPayload](ev)
		return taskEvent{task: p.EntityUUID, source: p.Source, name: p.Name}, err
	}
	p, err := events.DecodePayload[events.WorkPayload](ev)
	return taskEvent{task: p.EntityUUID, added: p.AddedLabelUUIDs, changed: p.ChangedFields}, err
}

// Handle runs the rules of one event. One that fails for a passing reason makes
// the event come again; the others are not held up and do not run twice.
func (s *AutomationRunner) Handle(ctx context.Context, ev events.Event) error {
	trace := engine.EventTrace(ev)
	if ev.TenantID == nil || len(trace) >= engine.MaxTrace {
		return nil
	}
	org := *ev.TenantID
	e, err := readTaskEvent(ev)
	if err != nil {
		return err
	}
	q := s.projects.q
	t, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: e.task})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	p, err := q.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: t.ProjectID})
	if err != nil {
		return err
	}
	rules, err := q.MatchWorkAutomations(ctx, db.MatchWorkAutomationsParams{
		OrganizationID: org, Triggers: e.triggers(ev.Name, t.AssigneeUserID.Valid), DepartmentID: p.OwnerDepartmentID, ProjectID: p.ID,
	})
	if err != nil || len(rules) == 0 {
		return err
	}
	if err := s.module.Gate(ctx, org); errors.Is(err, entitlement.ErrDenied) {
		return nil
	} else if err != nil {
		return err
	}
	var failures []error
	for _, rule := range rules {
		if !slices.Contains(trace, rule.Uuid.String()) {
			failures = append(failures, s.run(ctx, rule, ev.EventID, trace, t, e))
		}
	}
	return errors.Join(failures...)
}

func (s *AutomationRunner) run(ctx context.Context, rule db.AutomationRule, event uuid.UUID, trace []string, t db.WorkTask, e taskEvent) error {
	// The rule reaches as far as its owner does today. What they cannot see is
	// not even noted as a run.
	runs, err := s.manages(ctx, rule.OrganizationID, rule.CreatedBy, ruleObject(rule))
	if err != nil || !runs {
		return err
	}
	if sees, err := canView(ctx, s.projects.q, s.projects.check, rule.CreatedBy, t); err != nil || !sees {
		return err
	}
	conditions, actions, err := engine.DecodeRule(rule)
	if err != nil {
		return err
	}
	q := s.projects.q
	old, err := q.GetWorkAutomationExecution(ctx, db.GetWorkAutomationExecutionParams{OrganizationID: rule.OrganizationID, RuleID: rule.ID, EventID: event, WorkTaskID: t.ID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Only a match leaves a row: most events match nothing.
		data, err := s.facts(ctx, t, e)
		if err != nil {
			return err
		}
		if data == nil || !engine.Matches(conditions, data) {
			return nil
		}
	case err != nil:
		return err
	case old.Status == "succeeded":
		return nil
	}
	execution, err := q.ClaimWorkAutomationExecution(ctx, db.ClaimWorkAutomationExecutionParams{OrganizationID: rule.OrganizationID, RuleID: rule.ID, EventID: event, WorkTaskID: t.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("automation %s is already running for this event", rule.Uuid)
	}
	if err != nil {
		return err
	}
	err = engine.Perform(ctx, q, rule, execution, trace, actions, func(ctx context.Context, key uuid.UUID, a automodel.Action) error {
		return s.act(ctx, rule, t.Uuid, key, a)
	})
	var refused runError
	if errors.As(err, &refused) { // trying again changes nothing; the run says why
		return nil
	}
	return err
}

// facts are the values conditions test, nil when the task is gone. They are
// read for each rule, because an earlier one may have changed the task.
func (s *AutomationRunner) facts(ctx context.Context, t db.WorkTask, e taskEvent) (map[string]any, error) {
	rows, err := s.projects.q.ListWorkTasks(ctx, db.ListWorkTasksParams{OrganizationID: t.OrganizationID, ProjectID: t.ProjectID, Ids: []int64{t.ID}, LimitCount: 1})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	task := toTask(rows[0])
	labels, err := s.projects.q.ListWorkTaskLabels(ctx, db.ListWorkTaskLabelsParams{OrganizationID: t.OrganizationID, TaskIds: []int64{t.ID}})
	if err != nil {
		return nil, err
	}
	names, added, changed := []any{}, []any{}, []any{}
	for _, l := range labels {
		names = append(names, l.Name)
		if slices.Contains(e.added, l.Uuid) {
			added = append(added, l.Name)
		}
	}
	for _, f := range e.changed {
		changed = append(changed, f)
	}
	out := map[string]any{
		"title": task.Title, "status": task.Status.Name, "status_category": *task.Status.Category, "priority": task.Priority.Name,
		"labels": names, "added_labels": added, "changed_fields": changed, "is_subtask": task.Parent != nil,
	}
	if task.Assignee != nil {
		out["assignee"] = task.Assignee.UUID.String()
	}
	if task.StoryPoints != nil {
		out["story_points"] = float64(*task.StoryPoints)
	}
	if d := rows[0].DueDate; d.Valid {
		out["due_in_days"] = d.Time.Sub(time.Now().UTC().Truncate(24*time.Hour)).Hours() / 24
	}
	if e.source != "" {
		out["external"] = map[string]any{"source": e.source, "name": e.name}
	}
	return out, nil
}

// runError is a reason for which an action cannot be done, now or later.
type runError string

func (e runError) Error() string { return string(e) }

var runErrors = []string{
	model.RunBlocked, model.RunForbidden, model.RunArchived, model.RunItemMissing, model.RunPersonAccess,
	model.RunEstimate, model.RunLabelRequired, model.RunInvalid,
}

// asRunError tells the reasons apart from errors that may pass.
func asRunError(err error) error {
	var blocked *model.BlockedError
	var ve *ValidationError
	switch {
	case errors.As(err, &blocked):
		return runError(model.RunBlocked)
	case errors.As(err, &ve):
		switch ve.Field {
		case "assignee_uuid":
			return runError(model.RunPersonAccess)
		case "label_uuids":
			return runError(model.RunLabelRequired)
		}
		return runError(model.RunInvalid)
	case errors.Is(err, model.ErrStoryPointsRequired), errors.Is(err, model.ErrTimeRequired):
		return runError(model.RunEstimate)
	case errors.Is(err, model.ErrArchived):
		return runError(model.RunArchived)
	case errors.Is(err, model.ErrTaskForbidden), errors.Is(err, model.ErrForbidden), errors.Is(err, model.ErrTaskNotFound), errors.Is(err, model.ErrProjectNotFound):
		return runError(model.RunForbidden)
	default:
		return err
	}
}

// act does one action with the rights of the owner of the rule, through the
// same use cases as the screens.
func (s *AutomationRunner) act(ctx context.Context, rule db.AutomationRule, task, key uuid.UUID, a automodel.Action) error {
	org, user := rule.OrganizationID, rule.CreatedBy
	switch a.Type {
	case model.ActionAddComment:
		_, _, err := s.tasks.AddComment(ctx, org, user, task, model.CommentInput{Body: &a.Content})
		return asRunError(err)
	case model.ActionNotify:
		return s.tell(ctx, rule, task, key, a)
	case model.ActionAssign:
		return s.update(ctx, org, user, task, func(db.WorkTask) (model.TaskInput, error) {
			return model.TaskInput{AssigneeUUID: model.Optional[uuid.UUID]{Set: true, Value: &a.TargetUUID}}, nil
		})
	default:
		return s.update(ctx, org, user, task, func(t db.WorkTask) (model.TaskInput, error) { return s.setItem(ctx, t, a) })
	}
}

// update changes the task as it is now. A change of somebody else in between
// is no reason to give up.
func (s *AutomationRunner) update(ctx context.Context, org, user int64, task uuid.UUID, fn func(t db.WorkTask) (model.TaskInput, error)) error {
	var err error
	for range 3 {
		t, getErr := s.projects.q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: task})
		if errors.Is(getErr, pgx.ErrNoRows) {
			return runError(model.RunForbidden)
		}
		if getErr != nil {
			return getErr
		}
		in, inErr := fn(t)
		if inErr != nil {
			return inErr
		}
		in.Version = &t.Version
		if _, _, err = s.tasks.Update(ctx, org, user, task, in); !errors.Is(err, model.ErrTaskChanged) {
			return asRunError(err)
		}
	}
	return err
}

// setItem finds the status, priority or label by its name in the lists that
// count for the project of the task.
func (s *AutomationRunner) setItem(ctx context.Context, t db.WorkTask, a automodel.Action) (model.TaskInput, error) {
	q := s.projects.q
	p, err := q.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: t.OrganizationID, ID: t.ProjectID})
	if err != nil {
		return model.TaskInput{}, err
	}
	sets, rows, err := effectiveSets(ctx, q, t.OrganizationID, int8Of(p.OwnerDepartmentID), int8Of(p.ID))
	if err != nil {
		return model.TaskInput{}, err
	}
	id, ok := findItem(itemsOf(sets, rows, itemKind(a.Type)), a.Value)
	if !ok {
		return model.TaskInput{}, runError(model.RunItemMissing)
	}
	switch a.Type {
	case model.ActionSetStatus:
		return model.TaskInput{StatusUUID: &id}, nil
	case model.ActionSetPriority:
		return model.TaskInput{PriorityUUID: &id}, nil
	}
	old, err := q.ListWorkTaskLabels(ctx, db.ListWorkTaskLabelsParams{OrganizationID: t.OrganizationID, TaskIds: []int64{t.ID}})
	if err != nil {
		return model.TaskInput{}, err
	}
	labels := []uuid.UUID{}
	for _, l := range old {
		if l.Uuid != id {
			labels = append(labels, l.Uuid)
		}
	}
	if a.Type == model.ActionAddLabel {
		labels = append(labels, id)
	}
	return model.TaskInput{LabelUUIDs: &labels}, nil
}

// tell notifies a person who can see the task.
func (s *AutomationRunner) tell(ctx context.Context, rule db.AutomationRule, task, key uuid.UUID, a automodel.Action) error {
	q := s.projects.q
	user, err := q.GetOrganizationMemberUserID(ctx, db.GetOrganizationMemberUserIDParams{OrganizationID: rule.OrganizationID, UserUuid: a.TargetUUID})
	if errors.Is(err, pgx.ErrNoRows) {
		return runError(model.RunPersonAccess)
	}
	if err != nil {
		return err
	}
	ok, err := TaskFacts{Queries: q, Checker: s.projects.check}.CanView(ctx, rule.OrganizationID, user, task)
	if err != nil {
		return err
	}
	if !ok {
		return runError(model.RunPersonAccess)
	}
	url := "/work/tasks/" + task.String()
	_, err = s.notify.Enqueue(ctx, notifmodel.EnqueueInput{
		TenantID: &rule.OrganizationID, UserID: &user, Channels: []string{"inapp"}, Title: rule.Name, Body: a.Content,
		SourceEvent: "automation.executed", ActionURL: &url, Payload: map[string]any{"execution_key": key, "task_uuid": task},
	})
	return err
}
