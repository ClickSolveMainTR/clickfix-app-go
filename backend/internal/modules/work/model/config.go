package model

import (
	"errors"

	"github.com/google/uuid"
)

// ConfigResource is the activity resource of the configuration (TMS-21).
const ConfigResource = "work.config"

// Kinds of configuration. Each is one ordered set of items.
const (
	ConfigStatus   = "status"
	ConfigLabel    = "label"
	ConfigPriority = "priority"
	// Of requests (TMS-46).
	ConfigRequestStatus   = "request_status"
	ConfigRequestCategory = "request_category"
)

// Status categories. They are fixed: a status is named freely, and the rest of
// the module (boards, reports, automations) goes by its category.
const (
	CategoryTodo       = "todo"
	CategoryInProgress = "in_progress"
	CategoryInReview   = "in_review"
	CategoryDone       = "done"
	CategoryCancelled  = "cancelled"
)

// Categories of request statuses: the states of a conversation. A snoozed one is
// pending, a closed one resolved.
const (
	CategoryOpen     = "open"
	CategoryPending  = "pending"
	CategoryResolved = "resolved"
)

// Configuration errors.
var (
	// ErrConfigKindNotFound is an unknown kind of set.
	ErrConfigKindNotFound = errors.New("configuration kind not found")
	// ErrConfigChanged: the set is not the version the caller has seen.
	ErrConfigChanged = errors.New("the set was changed meanwhile; load it again")
	// ErrConfigRequired: the organization has nothing above it to inherit.
	ErrConfigRequired = errors.New("the set of the organization cannot be removed")
)

// ReplacementError: tasks use items the set that will count does not have, and
// nothing in it is an obvious match. The caller names one for each (TMS-22).
type ReplacementError struct{ Items []ConfigItem }

func (e *ReplacementError) Error() string {
	return "choose where the tasks of the removed items go"
}

// Replacement moves the tasks of an item to the item with this name in the set
// that will count. By name, since that item may not exist yet.
type Replacement struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}

// ConfigItem is one item of a set, such as a status or label.
type ConfigItem struct {
	UUID  uuid.UUID `json:"uuid"`
	Name  string    `json:"name"`
	Color string    `json:"color"`
	// Category is null except on statuses.
	Category *string `json:"category"`
	// IsDefault marks the priority of a new task; false on other kinds.
	IsDefault bool `json:"is_default"`
}

// ConfigSet is the set that counts for a scope.
type ConfigSet struct {
	// Source is the scope the set belongs to: organization, department or
	// project. Another scope than the one asked for means it is inherited.
	Source string `json:"source"`
	// Version is what a change must name; 0 while the set is inherited.
	Version int64        `json:"version"`
	Items   []ConfigItem `json:"items"`
}

// Config is the configuration that counts for a scope.
type Config struct {
	Statuses   ConfigSet `json:"statuses"`
	Labels     ConfigSet `json:"labels"`
	Priorities ConfigSet `json:"priorities"`
	// Of requests (TMS-46).
	RequestStatuses   ConfigSet `json:"request_statuses"`
	RequestCategories ConfigSet `json:"request_categories"`
	CanManage         bool      `json:"can_manage"`
}

// ConfigItemInput is an item of a saved set. With UUID it is an existing item
// of that set, without it a new one.
type ConfigItemInput struct {
	UUID      *uuid.UUID `json:"uuid"`
	Name      string     `json:"name"`
	Color     string     `json:"color"`
	Category  *string    `json:"category"`
	IsDefault bool       `json:"is_default"`
}

// ConfigSetInput replaces a set, in order.
type ConfigSetInput struct {
	Version int64             `json:"version"`
	Items   []ConfigItemInput `json:"items"`
	// Replacements answer a ReplacementError.
	Replacements []Replacement `json:"replacements"`
}

// ConfigResetInput is the optional body of a reset.
type ConfigResetInput struct {
	Replacements []Replacement `json:"replacements"`
}
