package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Customer statuses: an invitation is pending or expired until it is
// accepted; then the customer is active, or disabled with their account.
const (
	CustomerPending  = "pending"
	CustomerExpired  = "expired"
	CustomerActive   = "active"
	CustomerDisabled = "disabled"
)

// Customer and invitation errors.
var (
	ErrCustomerNotFound = errors.New("customer not found")
	ErrCustomerTaken    = errors.New("the address is already invited to the project")
	ErrInviteLimit      = errors.New("too many invitations, try again later")
	// ErrInvitationNotFound covers unknown, renewed and withdrawn links and
	// links of an archived project.
	ErrInvitationNotFound = errors.New("invitation not found")
	ErrInvitationExpired  = errors.New("invitation has expired")
	ErrInvitationUsed     = errors.New("invitation was already used")
	// ErrPortalAccountClosed: an invitation does not open a disabled account
	// or let a blocked contact in.
	ErrPortalAccountClosed = errors.New("the portal account is closed")
)

// ProjectCustomer is a customer of a project or an open invitation (TMS-45).
type ProjectCustomer struct {
	UUID       uuid.UUID  `json:"uuid"`
	Email      string     `json:"email"`
	Name       string     `json:"name"`
	Role       string     `json:"role"`
	Status     string     `json:"status"`
	ExpiresAt  time.Time  `json:"expires_at"`
	AcceptedAt *time.Time `json:"accepted_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// CustomerInput invites a customer to a project. Without Role they reach
// their own requests only.
type CustomerInput struct {
	Email string  `json:"email"`
	Role  *string `json:"role"`
}

// PortalInvitation is what the holder of a link sees before accepting.
type PortalInvitation struct {
	Organization PortalOrganization `json:"organization"`
	Project      string             `json:"project"`
	EmailMasked  string             `json:"email_masked"`
	Status       string             `json:"status"`
	ExpiresAt    time.Time          `json:"expires_at"`
	// HasAccount: the address already has a portal account, so no name is asked.
	HasAccount bool `json:"has_account"`
}

// AcceptInvitationInput names the customer; ignored when they have an account.
type AcceptInvitationInput struct {
	Name string `json:"name"`
}

// AcceptedInvitation tells the handler what to record.
type AcceptedInvitation struct {
	Customer, Project uuid.UUID
	// Account is set when the invitation opened a new account.
	Account *uuid.UUID
}
