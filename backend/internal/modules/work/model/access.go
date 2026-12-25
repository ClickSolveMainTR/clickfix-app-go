package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Access errors.
var (
	// ErrAccessForbidden: only tenant.work.admin looks at the access of others.
	ErrAccessForbidden = errors.New("only your own access, or anybody's with tenant.work.admin")
	// ErrPersonNotFound is somebody who is not in the organization.
	ErrPersonNotFound = errors.New("member not found")
)

// AccessFilter narrows the projects of a person.
type AccessFilter struct {
	Limit, Offset int32
	Q             string
	Archived      bool
}

// AccessPage is the projects one person can view, and why (TMS-14).
type AccessPage struct {
	Items []ProjectAccess
	Total int64
	// HasModuleAccess: without tenant.work.access the person cannot open the
	// module and none of this counts.
	HasModuleAccess bool
}

// ProjectAccess is one project somebody can view.
type ProjectAccess struct {
	Project Project `json:"project"`
	// Level is view, edit or manage.
	Level   string         `json:"level"`
	Reasons []AccessReason `json:"reasons"`
}

// AccessReason is one way to the project.
type AccessReason struct {
	// Kind is role, internal, owner or break_glass.
	Kind string `json:"kind"`
	// Role is viewer, editor, manager, or custom with CustomRole set.
	Role       string         `json:"role"`
	CustomRole *CustomRoleRef `json:"custom_role"`
	// Scope is where a role is given and Subject to whom; null for other kinds.
	Scope   *AccessRef `json:"scope"`
	Subject *AccessRef `json:"subject"`
	// ExpiresAt is null for access without an end.
	ExpiresAt *time.Time `json:"expires_at"`
}

// AccessRef names a project, department, team, organization or person.
type AccessRef struct {
	Type string    `json:"type"`
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}
