package model

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// TaskResource is the activity resource of tasks (TMS-22).
const TaskResource = "work.tasks"

// Task errors. A task of a project the caller may not see is ErrTaskNotFound.
var (
	ErrTaskNotFound = errors.New("task not found")
	// ErrTaskForbidden: the caller may see the project but not change its tasks.
	ErrTaskForbidden = errors.New("not allowed to change tasks of this project")
	// ErrDispatchForbidden: the caller may not give the task to a department.
	ErrDispatchForbidden = errors.New("dispatching needs permanent rights to edit the project and to manage its members")
	// ErrDispatchClosed: a closed task gives no access.
	ErrDispatchClosed = errors.New("the task is done or cancelled")
	// ErrDispatchPrivate: only people added to a private project see its tasks.
	ErrDispatchPrivate = errors.New("tasks of a private project cannot be dispatched")
	// ErrTaskChanged: the task is not the version the caller has seen.
	ErrTaskChanged = errors.New("the task was changed meanwhile; load it again")
)

// BlockedError: the task goes forward while tasks it waits for are still open
// (TMS-23). It is a warning: with IgnoreBlockers the change goes through.
type BlockedError struct{ Tasks []TaskRef }

func (e *BlockedError) Error() string {
	return "the task waits for open tasks; send ignore_blockers to go on"
}

// Types of a dependency, seen from the task it is set on.
const (
	DependencyBlocks    = "blocks"
	DependencyBlockedBy = "blocked_by"
)

// DependencyInput sets a dependency between two tasks.
type DependencyInput struct {
	Type string `json:"type"`
}

// UserRef is a person shown on a task.
type UserRef struct {
	UUID    uuid.UUID `json:"uuid"`
	Name    string    `json:"name"`
	Surname string    `json:"surname"`
}

// TaskRef is a task shown on another task.
type TaskRef struct {
	UUID  uuid.UUID `json:"uuid"`
	Code  string    `json:"code"`
	Title string    `json:"title"`
}

// TaskLink is the other task of a dependency.
type TaskLink struct {
	TaskRef
	Status ConfigItem `json:"status"`
}

// ProjectRef is the project of a task.
type ProjectRef struct {
	UUID uuid.UUID `json:"uuid"`
	Key  string    `json:"key"`
	Name string    `json:"name"`
}

// Task is a task in a list.
type Task struct {
	UUID uuid.UUID `json:"uuid"`
	// Code is the project key and the number of the task: MOB-123.
	Code     string       `json:"code"`
	Title    string       `json:"title"`
	Status   ConfigItem   `json:"status"`
	Priority ConfigItem   `json:"priority"`
	Labels   []ConfigItem `json:"labels"`
	Assignee *UserRef     `json:"assignee"`
	Parent   *TaskRef     `json:"parent"`
	// StartDate and DueDate are calendar days (2026-12-24) or null.
	StartDate   *string `json:"start_date"`
	DueDate     *string `json:"due_date"`
	StoryPoints *int16  `json:"story_points"`
	// Subtasks counts the tasks directly below this one.
	Subtasks int64 `json:"subtasks"`
	// OpenBlockers counts the tasks it waits for that are not done or cancelled.
	OpenBlockers int64     `json:"open_blockers"`
	Version      int64     `json:"version"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Dispatch is a department that works on a task of another department's
// project (TMS-61).
type Dispatch struct {
	Department   DepartmentRef `json:"department"`
	DispatchedAt time.Time     `json:"dispatched_at"`
}

// DispatchedTask is a task in the list of what was dispatched to the caller.
type DispatchedTask struct {
	Task
	Project ProjectRef `json:"project"`
}

// TaskDetail is one task.
type TaskDetail struct {
	Task
	// Description is Markdown.
	Description string `json:"description"`
	// Mentions are the people the description mentions (TMS-36).
	Mentions []UserRef  `json:"mentions"`
	Project  ProjectRef `json:"project"`
	// CanEdit covers every field; CanWork only the status, the assignee and the
	// story points, for a department the task is dispatched to.
	CanEdit     bool       `json:"can_edit"`
	CanWork     bool       `json:"can_work"`
	CanDispatch bool       `json:"can_dispatch"`
	Dispatches  []Dispatch `json:"dispatches"`
	// ViaDispatch: the caller does not see the project. Parent, subtasks and
	// dependencies are then left empty, and Statuses has what they may choose.
	ViaDispatch bool         `json:"via_dispatch"`
	Statuses    []ConfigItem `json:"statuses"`
	// BlockedBy are the tasks this one waits for, Blocks those that wait for it.
	BlockedBy []TaskLink `json:"blocked_by"`
	Blocks    []TaskLink `json:"blocks"`
	// Source is the chat message the task was opened from (TMS-43), for who
	// reads that conversation.
	Source *TaskSource `json:"source,omitempty"`
}

// TaskSource is the message a task was opened from. Kind is channel (a work
// channel) or chat (team chat).
type TaskSource struct {
	Kind        string    `json:"kind"`
	ThreadUUID  uuid.UUID `json:"thread_uuid"`
	MessageUUID uuid.UUID `json:"message_uuid"`
	Title       string    `json:"title"`
}

// MessageTask is a task opened from a chat message.
type MessageTask struct {
	MessageUUID uuid.UUID `json:"message_uuid"`
	TaskRef
}

// Optional tells a field that was left out (Set is false) from one that is
// null (Set without Value).
type Optional[T any] struct {
	Set   bool
	Value *T
}

// UnmarshalJSON implements json.Unmarshaler; it only runs for given fields.
func (o *Optional[T]) UnmarshalJSON(raw []byte) error {
	o.Set = true
	return json.Unmarshal(raw, &o.Value)
}

// TaskInput creates or changes a task; fields left out stay as they are, and
// null clears the ones that may be empty.
type TaskInput struct {
	// Version is what the caller has seen. Changes only, and required there.
	Version     *int64  `json:"version"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	// MentionUUIDs are the people the description mentions; left out they stay.
	MentionUUIDs *[]uuid.UUID        `json:"mention_uuids"`
	StatusUUID   *uuid.UUID          `json:"status_uuid"`
	PriorityUUID *uuid.UUID          `json:"priority_uuid"`
	LabelUUIDs   *[]uuid.UUID        `json:"label_uuids"`
	AssigneeUUID Optional[uuid.UUID] `json:"assignee_uuid"`
	ParentUUID   Optional[uuid.UUID] `json:"parent_uuid"`
	StartDate    Optional[string]    `json:"start_date"`
	DueDate      Optional[string]    `json:"due_date"`
	StoryPoints  Optional[int]       `json:"story_points"`
	// SourceMessageUUID is the chat message a new task comes from (TMS-43).
	SourceMessageUUID *uuid.UUID `json:"source_message_uuid"`
	// IgnoreBlockers answers a BlockedError. Changes only.
	IgnoreBlockers bool `json:"ignore_blockers"`
}

// TaskFilter narrows the task list of a project.
type TaskFilter struct {
	Limit, Offset int32
	// Q is part of the title or a whole code.
	Q string
	// A task passes when it has one of the values; an empty list is no filter.
	Statuses, Priorities, Labels, Assignees []uuid.UUID
	// Unassigned adds tasks without an assignee to those of Assignees.
	Unassigned bool
	Parent     *uuid.UUID
	// Root leaves subtasks out.
	Root bool
	// Sort is one of TaskSorts; empty is newest first.
	Sort     string
	SortDesc bool
}

// TaskSorts are the columns the task list can be sorted by.
var TaskSorts = []string{"code", "title", "status", "priority", "assignee", "start_date", "due_date", "story_points", "updated_at"}
