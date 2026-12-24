package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Role errors.
var (
	// ErrScopeNotFound is an unknown organization, department or team, or one
	// of another organization.
	ErrScopeNotFound = errors.New("scope not found")
	// ErrSubjectNotFound is an unknown person, team or department, or one of
	// another organization.
	ErrSubjectNotFound = errors.New("subject not found")
	// ErrRoleNotFound is a role name that is not viewer, editor or manager.
	ErrRoleNotFound = errors.New("role not found")
	// ErrRolesForbidden: the caller does not manage the scope.
	ErrRolesForbidden = errors.New("only a work manager of this scope or tenant.work.admin can do this")
)

// RoleRef names one role on a scope. Scope is organization, department or
// team; Subject is user, team or department and stands for its members.
type RoleRef struct {
	Scope       string
	ScopeUUID   uuid.UUID
	Role        string
	Subject     string
	SubjectUUID uuid.UUID
}

// RoleSubject is who a role is given to.
type RoleSubject struct {
	Type string    `json:"type"`
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
	// MemberCount is how many people the subject stands for; 1 for a user.
	MemberCount int64 `json:"member_count"`
}

// RoleAssignment is a role given directly on a scope.
type RoleAssignment struct {
	Role      string      `json:"role"`
	Subject   RoleSubject `json:"subject"`
	CreatedAt time.Time   `json:"created_at"`
	// StartsAt and ExpiresAt are null for a permanent role.
	StartsAt  *time.Time `json:"starts_at"`
	ExpiresAt *time.Time `json:"expires_at"`
}
