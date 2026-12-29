package model

import (
	"errors"

	"github.com/google/uuid"
)

// Goals (TMS-34).
const (
	GoalResource = "work.goal"

	GoalOrganization = "organization"
	GoalDepartment   = "department"
	GoalProject      = "project"
)

// ErrGoalNotFound is a goal that is not there or that the caller may not see.
var ErrGoalNotFound = errors.New("work: goal not found")

// GoalRef names the department or project of a goal.
type GoalRef struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}

// Goal is one node of the tree. Progress is 0-100 over PartCount parts: linked
// tasks, linked milestones and the goals below, each weighing the same.
type Goal struct {
	UUID        uuid.UUID  `json:"uuid"`
	ParentUUID  *uuid.UUID `json:"parent_uuid"`
	Scope       string     `json:"scope"`
	Department  *GoalRef   `json:"department"`
	Project     *GoalRef   `json:"project"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	DueDate     *string    `json:"due_date"`
	Progress    int        `json:"progress"`
	PartCount   int        `json:"part_count"`
	CanManage   bool       `json:"can_manage"`
}

// GoalList is the tree as a flat list.
type GoalList struct {
	Items []Goal `json:"items"`
	// CanCreateOrganization: a goal of the whole organization may be set up.
	CanCreateOrganization bool `json:"can_create_organization"`
}

// GoalTask is a linked task the caller may see.
type GoalTask struct {
	UUID  uuid.UUID `json:"uuid"`
	Code  string    `json:"code"`
	Title string    `json:"title"`
	Done  bool      `json:"done"`
}

// GoalMilestone is a linked milestone the caller may see.
type GoalMilestone struct {
	UUID        uuid.UUID `json:"uuid"`
	Name        string    `json:"name"`
	ProjectName string    `json:"project_name"`
	Progress    int       `json:"progress"`
}

// GoalDetail is a goal with what is linked to it. HiddenCount counts the links
// of projects the caller does not see; they count in the progress.
type GoalDetail struct {
	Goal        Goal            `json:"goal"`
	Tasks       []GoalTask      `json:"tasks"`
	Milestones  []GoalMilestone `json:"milestones"`
	HiddenCount int             `json:"hidden_count"`
}

// GoalInput creates or changes a goal. Where it belongs (Scope, the department
// or project, the parent) is set at creation and stays. An empty DueDate clears
// the date.
type GoalInput struct {
	Name           *string    `json:"name"`
	Description    *string    `json:"description"`
	DueDate        *string    `json:"due_date"`
	Scope          string     `json:"scope"`
	DepartmentUUID *uuid.UUID `json:"department_uuid"`
	ProjectUUID    *uuid.UUID `json:"project_uuid"`
	ParentUUID     *uuid.UUID `json:"parent_uuid"`
}
