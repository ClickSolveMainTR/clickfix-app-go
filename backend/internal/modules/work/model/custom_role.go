package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// CustomRoles is the activity resource of custom roles (TMS-9).
const CustomRoles = "work.custom_roles"

// Custom role errors.
var (
	ErrRoleNameTaken = errors.New("the department already has a role with this name")
	ErrRoleInUse     = errors.New("the role is still given to somebody; take it away first")
)

// CustomRoleRef names a custom role in a list of given roles.
type CustomRoleRef struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}

// CustomRole is a named list of permissions of one department.
type CustomRole struct {
	UUID           uuid.UUID `json:"uuid"`
	DepartmentUUID uuid.UUID `json:"department_uuid"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Permissions    []string  `json:"permissions"`
	// AssignmentCount is how many times the role is given now.
	AssignmentCount int64     `json:"assignment_count"`
	Version         int64     `json:"version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// CustomRoleInput creates or changes a custom role; nil fields stay as they
// are. View is always part of the permissions.
type CustomRoleInput struct {
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Permissions *[]string `json:"permissions"`
}

// CustomRoleMeta says which permissions exist and which the caller may use.
type CustomRoleMeta struct {
	Permissions []CustomRolePermission `json:"permissions"`
}

// CustomRolePermission is one permission a custom role can have.
type CustomRolePermission struct {
	Key     string `json:"key"`
	Allowed bool   `json:"allowed"`
}
