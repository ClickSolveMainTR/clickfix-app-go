package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// TimeResource is the activity resource of time entries (TMS-31).
const TimeResource = "work.time_entries"

// Time tracking errors (TMS-31).
var (
	ErrTimeNotFound  = errors.New("time entry not found")
	ErrTimeForbidden = errors.New("only the person or a manager of the project may change this time entry")
	ErrTimerRunning  = errors.New("you already have a running timer; stop it first")
	ErrNoTimer       = errors.New("you have no running timer")
	ErrTimeOverlap   = errors.New("the time overlaps another entry of this person")
	// The task may not be closed, or stay closed, without what its project asks for.
	ErrStoryPointsRequired = errors.New("this task cannot be closed without story points")
	ErrTimeRequired        = errors.New("this task cannot be closed without a time entry")
)

// TimeEntry is one stretch of work on a task. A running timer has no EndedAt
// and no Seconds.
type TimeEntry struct {
	UUID uuid.UUID `json:"uuid"`
	User UserRef   `json:"user"`
	// Task and Project are null when the caller may no longer see the project.
	Task      *TaskRef    `json:"task"`
	Project   *ProjectRef `json:"project"`
	StartedAt time.Time   `json:"started_at"`
	EndedAt   *time.Time  `json:"ended_at"`
	Seconds   *int64      `json:"seconds"`
	Note      string      `json:"note"`
	// Manual entries were typed in; the others come from the timer.
	Manual  bool `json:"manual"`
	CanEdit bool `json:"can_edit"`
}

// Timer is the running timer of the caller, or null.
type Timer struct {
	Timer *TimeEntry `json:"timer"`
}

// UserTime is the finished time of one person.
type UserTime struct {
	User    UserRef `json:"user"`
	Seconds int64   `json:"seconds"`
}

// TaskTimeTotal is the finished time of one task.
type TaskTimeTotal struct {
	Task    TaskRef `json:"task"`
	Seconds int64   `json:"seconds"`
}

// TaskTime is the time of one task. Entries are the newest ones; the totals
// cover all of them. Running timers are not counted.
type TaskTime struct {
	TotalSeconds int64       `json:"total_seconds"`
	ByUser       []UserTime  `json:"by_user"`
	Entries      []TimeEntry `json:"entries"`
	// CanLog: the caller may add time to this task.
	CanLog bool `json:"can_log"`
}

// ProjectTime is the finished time of a project.
type ProjectTime struct {
	TotalSeconds int64           `json:"total_seconds"`
	ByUser       []UserTime      `json:"by_user"`
	ByTask       []TaskTimeTotal `json:"by_task"`
}

// TimeInput adds or corrects an entry; fields left out stay as they are.
type TimeInput struct {
	StartedAt *time.Time `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	Note      *string    `json:"note"`
}

// TimerInput starts a timer.
type TimerInput struct {
	Note string `json:"note"`
}
