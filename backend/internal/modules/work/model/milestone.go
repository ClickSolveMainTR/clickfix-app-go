package model

import (
	"errors"

	"github.com/google/uuid"
)

// MilestoneResource is the activity resource of milestones (TMS-33).
const MilestoneResource = "work.milestones"

// ErrMilestoneNotFound is also the answer when the caller may not see the project.
var ErrMilestoneNotFound = errors.New("milestone not found")

// Milestone is a goal of a project. The counts are of the tasks linked to it;
// cancelled tasks do not count.
type Milestone struct {
	UUID        uuid.UUID `json:"uuid"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	DueDate     *string   `json:"due_date"`
	Tasks       int64     `json:"tasks"`
	DoneTasks   int64     `json:"done_tasks"`
	Points      int64     `json:"points"`
	DonePoints  int64     `json:"done_points"`
}

// MilestoneList is the milestones of a project, by due date; those without one
// come last.
type MilestoneList struct {
	Items     []Milestone `json:"items"`
	Unit      string      `json:"unit"`
	CanManage bool        `json:"can_manage"`
	CanEdit   bool        `json:"can_edit"`
}

// MilestoneDetail is a milestone with its tasks.
type MilestoneDetail struct {
	Milestone Milestone    `json:"milestone"`
	Tasks     []SprintTask `json:"tasks"`
}

// MilestoneInput creates or changes a milestone; on a change, fields left out
// stay. An empty due_date takes the date away.
type MilestoneInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	DueDate     *string `json:"due_date"`
}

// TaskMilestoneInput links a task to a milestone; null unlinks it.
type TaskMilestoneInput struct {
	MilestoneUUID *uuid.UUID `json:"milestone_uuid"`
}
