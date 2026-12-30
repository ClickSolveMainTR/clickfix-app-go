package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Values of the assignee filter besides the uuid of a person.
const (
	AssigneeMe   = "me"
	AssigneeNone = "none"
)

const (
	// MaxTaskFilterValues is how many values one filter of the list takes.
	MaxTaskFilterValues = 50
	// MaxTaskCodes is how many codes one lookup takes (TMS-36).
	MaxTaskCodes = 50
	// MaxBulkTasks is how many tasks one bulk change takes: a page of the list.
	MaxBulkTasks = 100
)

// ErrViewNotFound: no such view, or a personal one of somebody else.
var ErrViewNotFound = errors.New("view not found")

// TaskViewFilters are the filters and the order a view stores. They mirror the
// query of the list; items that are gone since then simply match nothing.
type TaskViewFilters struct {
	Q        string      `json:"q,omitempty"`
	Status   []uuid.UUID `json:"status,omitempty"`
	Priority []uuid.UUID `json:"priority,omitempty"`
	Label    []uuid.UUID `json:"label,omitempty"`
	// Assignee has uuids of people, AssigneeMe (whoever looks) and AssigneeNone.
	Assignee []string `json:"assignee,omitempty"`
	// Root leaves subtasks out.
	Root bool `json:"root,omitempty"`
	// Sort is one of TaskSorts, with "-" in front for descending.
	Sort string `json:"sort,omitempty"`
}

// TaskView is a saved view of the task list of a project (TMS-26).
type TaskView struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
	// Shared views are seen by everybody who sees the project.
	Shared    bool            `json:"shared"`
	Filters   TaskViewFilters `json:"filters"`
	CanEdit   bool            `json:"can_edit"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// TaskViewInput creates or changes a view. Shared is for new ones only.
type TaskViewInput struct {
	Name    *string          `json:"name"`
	Shared  bool             `json:"shared"`
	Filters *TaskViewFilters `json:"filters"`
}

// TaskBulkInput gives many tasks of a project the same status, priority or
// assignee.
type TaskBulkInput struct {
	TaskUUIDs    []uuid.UUID         `json:"task_uuids"`
	StatusUUID   *uuid.UUID          `json:"status_uuid"`
	PriorityUUID *uuid.UUID          `json:"priority_uuid"`
	AssigneeUUID Optional[uuid.UUID] `json:"assignee_uuid"`
	// IgnoreBlockers answers the tasks that failed with WORK_TASK_BLOCKED.
	IgnoreBlockers bool `json:"ignore_blockers"`
}

// TaskBulkChange is a task a bulk change has changed.
type TaskBulkChange struct {
	UUID   uuid.UUID
	Code   string
	Fields []string
}

// TaskBulkFailure is a task a bulk change has left as it was.
type TaskBulkFailure struct {
	UUID uuid.UUID `json:"uuid"`
	Err  error     `json:"-"`
	// Code is the error code a change of this task alone would get.
	Code    string `json:"code"`
	Message string `json:"message"`
}

// TaskCategories are the status categories in their order; OpenTaskCategories
// those of tasks that are not finished.
var (
	TaskCategories     = []string{CategoryTodo, CategoryInProgress, CategoryInReview, CategoryDone, CategoryCancelled}
	OpenTaskCategories = []string{CategoryTodo, CategoryInProgress, CategoryInReview}
)

// AssignedFilter narrows the tasks assigned to the caller (CF-289).
type AssignedFilter struct {
	Limit, Offset int32
	// Project keeps the tasks of one project.
	Project *uuid.UUID
	// Categories are status categories; empty means OpenTaskCategories.
	Categories []string
}
