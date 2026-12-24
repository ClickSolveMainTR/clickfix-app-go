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

// Configuration errors.
var (
	// ErrConfigKindNotFound is a kind other than status, label and priority.
	ErrConfigKindNotFound = errors.New("configuration kind not found")
	// ErrConfigChanged: the set is not the version the caller has seen.
	ErrConfigChanged = errors.New("the set was changed meanwhile; load it again")
	// ErrConfigRequired: the organization has nothing above it to inherit.
	ErrConfigRequired = errors.New("the set of the organization cannot be removed")
)

// ConfigItem is one status, label or priority.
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
	CanManage  bool      `json:"can_manage"`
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
}
