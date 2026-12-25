package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// AccessRequestResource is the audit resource of access requests (TMS-62).
const AccessRequestResource = "work.access_requests"

// Status of an access request.
const (
	RequestPending   = "pending"
	RequestApproved  = "approved"
	RequestRejected  = "rejected"
	RequestCancelled = "cancelled"
)

// Access request errors.
var (
	// ErrRequestNotFound is an unknown request, or one the caller may not
	// decide on.
	ErrRequestNotFound = errors.New("access request not found")
	ErrRequestPending  = errors.New("you already have a pending request for this project")
	ErrRequestDecided  = errors.New("the request is not pending any more")
	ErrRequestLimit    = errors.New("too many access requests, try again later")
	// ErrRequestForbidden: somebody decides on their own request, or asks
	// without being a member of the organization.
	ErrRequestForbidden = errors.New("requests are made by members of the organization and decided by somebody else")
	// ErrAccessHeld is said only about projects the caller sees.
	ErrAccessHeld = errors.New("you already have this access")
)

// AccessRequestInput asks for access to a project; without duration_days it is
// for seven days from the approval.
type AccessRequestInput struct {
	Role         string `json:"role"`
	Reason       string `json:"reason"`
	DurationDays *int   `json:"duration_days"`
}

// AccessApproval approves a request. The role may be lower than the one asked
// for; empty fields give what was asked for.
type AccessApproval struct {
	Role         *string `json:"role"`
	DurationDays *int    `json:"duration_days"`
}

// AccessRejection rejects a request; the person who asked reads the reason.
type AccessRejection struct {
	Reason string `json:"reason"`
}

// AccessRequestFilter narrows the list.
type AccessRequestFilter struct {
	Limit, Offset int32
	// ToDecide lists what the caller may decide on instead of their own.
	ToDecide bool
	Status   string
}

// AccessRequestPerson is who asks.
type AccessRequestPerson struct {
	UUID    uuid.UUID `json:"uuid"`
	Name    string    `json:"name"`
	Surname string    `json:"surname"`
}

// AccessRequestProject names the project.
type AccessRequestProject struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// AccessRequest is a request for temporary access to a project (TMS-62).
type AccessRequest struct {
	UUID        uuid.UUID `json:"uuid"`
	ProjectUUID uuid.UUID `json:"project_uuid"`
	// Project is null while the caller cannot see the project, whether it
	// exists or not.
	Project      *AccessRequestProject `json:"project"`
	User         AccessRequestPerson   `json:"user"`
	Role         string                `json:"role"`
	DurationDays int32                 `json:"duration_days"`
	Reason       string                `json:"reason"`
	Status       string                `json:"status"`
	CreatedAt    time.Time             `json:"created_at"`
	DecidedAt    *time.Time            `json:"decided_at"`
	// DecisionReason is set on a rejected request.
	DecisionReason *string `json:"decision_reason"`
	// GrantedRole and ExpiresAt are what an approved request gave.
	GrantedRole *string    `json:"granted_role"`
	ExpiresAt   *time.Time `json:"expires_at"`
}
