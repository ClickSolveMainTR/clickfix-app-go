package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// SprintResource is the activity resource of sprints (TMS-32).
const SprintResource = "work.sprints"

// Sprint states.
const (
	SprintPlanned = "planned"
	SprintActive  = "active"
	SprintClosed  = "closed"
)

// Units a burndown is measured in.
const (
	UnitTasks  = "tasks"
	UnitPoints = "points"
)

// Sprint errors (TMS-32).
var (
	ErrSprintNotFound = errors.New("sprint not found")
	ErrSprintActive   = errors.New("this project already has an active sprint")
	ErrSprintState    = errors.New("the sprint is not in a state that allows this")
	ErrSprintNoNext   = errors.New("there is no planned sprint for the unfinished tasks; create one or move them to the backlog")
)

// Sprint is a time box of a project. The counts are of what is in it now;
// cancelled tasks do not count.
type Sprint struct {
	UUID       uuid.UUID  `json:"uuid"`
	Name       string     `json:"name"`
	Goal       string     `json:"goal"`
	StartDate  string     `json:"start_date"`
	EndDate    string     `json:"end_date"`
	Status     string     `json:"status"`
	ClosedAt   *time.Time `json:"closed_at"`
	Tasks      int64      `json:"tasks"`
	DoneTasks  int64      `json:"done_tasks"`
	Points     int64      `json:"points"`
	DonePoints int64      `json:"done_points"`
}

// SprintList is the sprints of a project: open ones by start date, closed ones
// after them.
type SprintList struct {
	Items     []Sprint `json:"items"`
	Unit      string   `json:"unit"`
	CanManage bool     `json:"can_manage"`
	CanEdit   bool     `json:"can_edit"`
}

// SprintTask is a task of a sprint.
type SprintTask struct {
	UUID           uuid.UUID `json:"uuid"`
	Code           string    `json:"code"`
	Title          string    `json:"title"`
	StatusName     string    `json:"status_name"`
	StatusCategory string    `json:"status_category"`
	StoryPoints    *int16    `json:"story_points"`
	Assignee       *UserRef  `json:"assignee"`
}

// BurndownDay is the scope and the open part of a sprint at the end of a day (UTC).
type BurndownDay struct {
	Date            string `json:"date"`
	TotalTasks      int64  `json:"total_tasks"`
	RemainingTasks  int64  `json:"remaining_tasks"`
	TotalPoints     int64  `json:"total_points"`
	RemainingPoints int64  `json:"remaining_points"`
}

// SprintDetail is a sprint with its tasks and burndown.
type SprintDetail struct {
	Sprint   Sprint        `json:"sprint"`
	Tasks    []SprintTask  `json:"tasks"`
	Burndown []BurndownDay `json:"burndown"`
}

// SprintInput creates or changes a sprint; on a change, fields left out stay.
type SprintInput struct {
	Name      *string `json:"name"`
	Goal      *string `json:"goal"`
	StartDate *string `json:"start_date"`
	EndDate   *string `json:"end_date"`
}

// SprintCloseInput says where unfinished tasks go: the named sprint, else the
// next planned one, or the backlog.
type SprintCloseInput struct {
	NextSprintUUID *uuid.UUID `json:"next_sprint_uuid"`
	ToBacklog      bool       `json:"to_backlog"`
}

// SprintCloseResult says what closing did.
type SprintCloseResult struct {
	Moved int `json:"moved"`
	// NextSprintUUID is null when nothing moved or the tasks went to the backlog.
	NextSprintUUID *uuid.UUID `json:"next_sprint_uuid"`
}

// TaskSprintInput puts a task into a sprint; null takes it out.
type TaskSprintInput struct {
	SprintUUID *uuid.UUID `json:"sprint_uuid"`
}
