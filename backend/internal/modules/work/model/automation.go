package model

import (
	"errors"
	"time"

	automation "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/automation/model"
	"github.com/google/uuid"
)

// AutomationResource is the audit resource of automation rules (TMS-28).
const AutomationResource = "work.automations"

// ErrAutomationNotFound: no such rule, or not one the caller may see.
var ErrAutomationNotFound = errors.New("automation not found")

// Triggers of a rule. A new task also triggers label_added and
// assignee_changed when it starts with labels or an assignee.
const (
	TriggerTaskCreated     = "work.task.created"
	TriggerTaskUpdated     = "work.task.updated"
	TriggerStatusChanged   = "work.task.status_changed"
	TriggerLabelAdded      = "work.task.label_added"
	TriggerPriorityChanged = "work.task.priority_changed"
	TriggerAssigneeChanged = "work.task.assignee_changed"
	TriggerDatesChanged    = "work.task.dates_changed"
	TriggerExternal        = "work.task.external"
)

// AutomationTriggers are all triggers.
var AutomationTriggers = []string{
	TriggerTaskCreated, TriggerTaskUpdated, TriggerStatusChanged, TriggerLabelAdded,
	TriggerPriorityChanged, TriggerAssigneeChanged, TriggerDatesChanged, TriggerExternal,
}

// AutomationFields are what a condition can test. Statuses, priorities and
// labels go by name, because a project may have its own copies of those of its
// department. A field without a value (assignee, due_in_days) does not exist.
var AutomationFields = []string{
	"title", "status", "status_category", "priority", "labels", "added_labels", "assignee", "due_in_days",
	"story_points", "is_subtask", "changed_fields", "external.source", "external.name",
}

// Actions of a rule. Value is the name of a status, priority or label,
// TargetUUID a person and Content the text of a comment or notification.
const (
	ActionAssign      = "assign_user"
	ActionSetStatus   = "set_status"
	ActionSetPriority = "set_priority"
	ActionAddLabel    = "add_label"
	ActionRemoveLabel = "remove_label"
	ActionAddComment  = "add_comment"
	ActionNotify      = "notify"
)

// Why an action could not be done (AutomationRun.Error).
const (
	RunBlocked       = "blocked"
	RunForbidden     = "forbidden"
	RunArchived      = "archived"
	RunItemMissing   = "item_missing"
	RunPersonAccess  = "person_no_access"
	RunEstimate      = "estimate_required"
	RunLabelRequired = "label_required"
	RunInvalid       = "invalid"
	RunInternal      = "internal"
)

// AutomationScope is the project or department of a rule. A rule of a
// department counts for every project it owns.
type AutomationScope struct {
	Type string    `json:"type"`
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}

// Automation is a rule: trigger, conditions, actions.
type Automation struct {
	UUID       uuid.UUID            `json:"uuid"`
	Name       string               `json:"name"`
	Trigger    string               `json:"trigger"`
	Conditions automation.Condition `json:"conditions"`
	Actions    []automation.Action  `json:"actions"`
	Enabled    bool                 `json:"enabled"`
	Scope      AutomationScope      `json:"scope"`
	// Owner is who saved the rule last. It acts with their rights.
	Owner UserRef `json:"owner"`
	// People are the members that the actions and conditions name.
	People []UserRef `json:"people"`
	// Paused: the owner left or no longer manages the scope, so the rule does
	// not run until a manager saves it.
	Paused    bool      `json:"paused"`
	CanEdit   bool      `json:"can_edit"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AutomationInput creates or replaces a rule.
type AutomationInput struct {
	Name       string               `json:"name"`
	Trigger    string               `json:"trigger"`
	Conditions automation.Condition `json:"conditions"`
	Actions    []automation.Action  `json:"actions"`
	Enabled    bool                 `json:"enabled"`
}

// AutomationSwitch turns a rule on or off; the owner stays.
type AutomationSwitch struct {
	Enabled *bool `json:"enabled"`
}

// AutomationRun is one time a rule matched.
type AutomationRun struct {
	UUID   uuid.UUID `json:"uuid"`
	Status string    `json:"status"`
	// Error is one of the Run codes; empty when it worked.
	Error string `json:"error"`
	// Task is null when the caller may not see it or it was deleted.
	Task      *TaskRef  `json:"task"`
	CreatedAt time.Time `json:"created_at"`
}
