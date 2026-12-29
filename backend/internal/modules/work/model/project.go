package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Resource is the activity and table resource of projects (TMS-20).
const Resource = "work.projects"

// Project errors. A project the caller may not see is ErrProjectNotFound, so
// its existence is not revealed.
var (
	ErrProjectNotFound     = errors.New("project not found")
	ErrMemberNotFound      = errors.New("member not found")
	ErrEnvironmentNotFound = errors.New("environment not found")
	ErrForbidden           = errors.New("not allowed for this project")
	ErrKeyTaken            = errors.New("project key is already used")
	ErrEnvironmentTaken    = errors.New("environment name is already used")
	ErrArchived            = errors.New("project is archived")
	// ErrKeyLocked: the key is part of the codes of the tasks (MOB-123).
	ErrKeyLocked   = errors.New("the key cannot change once the project has tasks")
	ErrLastManager = errors.New("a project needs at least one manager")
	// ErrManagerRequired stops a departure. It names no project: whoever
	// removes the person may not see them.
	ErrManagerRequired = errors.New("the person is the only permanent manager of a project that has other members; choose another permanent manager first")
)

// DepartmentRef is a department shown on a project.
type DepartmentRef struct {
	UUID  uuid.UUID `json:"uuid"`
	Name  string    `json:"name"`
	Color string    `json:"color"`
}

// Project is a project in a list.
type Project struct {
	UUID            uuid.UUID     `json:"uuid"`
	Key             string        `json:"key"`
	Name            string        `json:"name"`
	Description     string        `json:"description"`
	Privacy         string        `json:"privacy"`
	OwnerDepartment DepartmentRef `json:"owner_department"`
	// LabelRequired: every task needs at least one label (TMS-22).
	LabelRequired bool `json:"label_required"`
	// EstimationMeasure is the own setting, null when the department decides (TMS-30).
	EstimationMeasure          *string `json:"estimation_measure"`
	EffectiveEstimationMeasure string  `json:"effective_estimation_measure"`
	// AIEnabled is the own setting, null when the privacy decides (TMS-72).
	AIEnabled          *bool      `json:"ai_enabled"`
	EffectiveAIEnabled bool       `json:"effective_ai_enabled"`
	Version            int64      `json:"version"`
	ArchivedAt         *time.Time `json:"archived_at"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// ProjectDetail is one project with its settings and what the caller may do.
type ProjectDetail struct {
	Project
	Departments  []DepartmentRef `json:"departments"`
	Environments []Environment   `json:"environments"`
	CanEdit      bool            `json:"can_edit"`
	CanManage    bool            `json:"can_manage"`
	// Parts of CanManage that a custom role can give alone (TMS-9).
	CanEditSettings  bool `json:"can_edit_settings"`
	CanManageMembers bool `json:"can_manage_members"`
	// HasTasks: the key can no longer change.
	HasTasks bool `json:"has_tasks"`
}

// ProjectInput creates or changes a project; nil fields stay as they are.
type ProjectInput struct {
	Key                 *string    `json:"key"`
	Name                *string    `json:"name"`
	Description         *string    `json:"description"`
	Privacy             *string    `json:"privacy"`
	OwnerDepartmentUUID *uuid.UUID `json:"owner_department_uuid"`
	LabelRequired       *bool      `json:"label_required"`
	// EstimationMeasure: null follows the department again.
	EstimationMeasure Optional[string] `json:"estimation_measure"`
	// AIEnabled: null follows the privacy again: closed when private (TMS-72).
	AIEnabled Optional[bool] `json:"ai_enabled"`
	// Replacements answer a ReplacementError of a new owner department.
	Replacements []Replacement `json:"replacements"`
}

// ProjectFilter narrows the project list.
type ProjectFilter struct {
	Limit, Offset int32
	Q             string
	Archived      bool
	Department    *uuid.UUID
}

// ProjectMember is a direct member of a project.
type ProjectMember struct {
	UUID     uuid.UUID `json:"uuid"`
	Email    string    `json:"email"`
	Name     string    `json:"name"`
	Surname  string    `json:"surname"`
	Status   string    `json:"status"`
	Role     string    `json:"role"`
	JoinedAt time.Time `json:"joined_at"`
	// StartsAt and ExpiresAt are null for a permanent member.
	StartsAt  *time.Time `json:"starts_at"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// MemberInput sets the role of a project member; without Temporary it is
// permanent.
type MemberInput struct {
	Role      string     `json:"role"`
	Temporary *Temporary `json:"temporary"`
}

// DepartmentsInput replaces the contributing departments.
type DepartmentsInput struct {
	DepartmentUUIDs []uuid.UUID `json:"department_uuids"`
}

// Environment is where a project runs.
type Environment struct {
	UUID uuid.UUID `json:"uuid"`
	Kind string    `json:"kind"`
	Name string    `json:"name"`
	URL  string    `json:"url"`
}

// EnvironmentInput creates or changes an environment.
type EnvironmentInput struct {
	Kind *string `json:"kind"`
	Name *string `json:"name"`
	URL  *string `json:"url"`
}
