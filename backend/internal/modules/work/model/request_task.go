package model

import "github.com/google/uuid"

// Why a task of a request is opened in a project (TMS-51).
const (
	TargetByCategory   = "category"
	TargetByDepartment = "department"
	// TargetByRequest: nothing is set up, so it is the project of the request.
	TargetByRequest = "request"
)

// TaskProgress says how far the tasks of a request are. What is neither done
// nor cancelled is open. A request is never resolved by its tasks.
type TaskProgress struct {
	Total     int64 `json:"total"`
	Done      int64 `json:"done"`
	Cancelled int64 `json:"cancelled"`
}

// RequestTask is a task of a request.
type RequestTask struct {
	TaskLink
	Project ProjectRef `json:"project"`
}

// RequestTarget is where a task of a request is opened unless the agent picks
// another project.
type RequestTarget struct {
	// Project is null when the caller may not open tasks there; it is not named.
	Project *ProjectRef `json:"project"`
	// By is category, department or request.
	By string `json:"by"`
}

// RequestTasks are the tasks of a request that the caller sees.
type RequestTasks struct {
	Items []RequestTask `json:"items"`
	// Progress counts all of them, also those the caller does not see.
	Progress TaskProgress `json:"progress"`
	// Target is null for who may not change the request.
	Target *RequestTarget `json:"target"`
}

// RequestTaskInput opens a task from a request.
type RequestTaskInput struct {
	ProjectUUID uuid.UUID `json:"project_uuid"`
	TaskInput
}

// TaskRequest is a request of a task.
type TaskRequest struct {
	UUID    uuid.UUID  `json:"uuid"`
	Number  int64      `json:"number"`
	Subject string     `json:"subject"`
	Status  ConfigItem `json:"status"`
	Project ProjectRef `json:"project"`
}

// TaskRequests are the requests of a task that the caller sees.
type TaskRequests struct {
	Items []TaskRequest `json:"items"`
	// Hidden counts those the caller does not see.
	Hidden int `json:"hidden"`
}

// RequestRule says in which project tasks from requests of one category or one
// department are opened. Exactly one of the two is set.
type RequestRule struct {
	Category   *ConfigItem    `json:"category"`
	Department *DepartmentRef `json:"department"`
	// Project is null when the caller does not see it.
	Project *ProjectRef `json:"project"`
	// Archived: the project takes no tasks, so the rule does not count.
	Archived bool `json:"archived"`
}

// RequestRuleInput sets one rule; without a project it is removed.
type RequestRuleInput struct {
	CategoryUUID   *uuid.UUID `json:"category_uuid"`
	DepartmentUUID *uuid.UUID `json:"department_uuid"`
	ProjectUUID    *uuid.UUID `json:"project_uuid"`
}
