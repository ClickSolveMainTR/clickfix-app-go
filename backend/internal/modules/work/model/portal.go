package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// PortalResource is the activity resource of portal accounts (TMS-44).
const PortalResource = "work.portal_accounts"

// Portal roles: own reaches the customer's own requests, all reaches all
// requests. TMS-46 applies them to requests.
const (
	PortalRoleOwn = "own"
	PortalRoleAll = "all"
)

// Portal account statuses.
const (
	PortalActive   = "active"
	PortalDisabled = "disabled"
)

// Portal errors.
var (
	ErrPortalNotFound        = errors.New("portal not found")
	ErrPortalAccountNotFound = errors.New("portal account not found")
	ErrPortalContactNotFound = errors.New("contact not found")
	ErrPortalContactTaken    = errors.New("the contact already has a portal account")
	ErrPortalEmailTaken      = errors.New("another portal account uses this email")
	// ErrPortalCode covers wrong, expired, exhausted and used codes, and
	// addresses without an account, so the answer does not tell them apart.
	ErrPortalCode = errors.New("the code is wrong or has expired")
	// ErrPortalSession is a missing, expired or closed portal session.
	ErrPortalSession = errors.New("sign in to the portal")
)

// PortalContact is the contact a portal account belongs to.
type PortalContact struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}

// PortalAccount is a customer's portal account as the panel shows it.
type PortalAccount struct {
	UUID        uuid.UUID     `json:"uuid"`
	Email       string        `json:"email"`
	Role        string        `json:"role"`
	Status      string        `json:"status"`
	Contact     PortalContact `json:"contact"`
	LastLoginAt *time.Time    `json:"last_login_at"`
	CreatedAt   time.Time     `json:"created_at"`
}

// PortalAccountInput creates an account. Without Email the contact's own
// address is used; without Role the account reaches its own requests only.
type PortalAccountInput struct {
	ContactUUID uuid.UUID `json:"contact_uuid"`
	Email       *string   `json:"email"`
	Role        *string   `json:"role"`
}

// PortalAccountPatch changes an account; nil fields stay as they are.
type PortalAccountPatch struct {
	Role   *string `json:"role"`
	Status *string `json:"status"`
}

// PortalAccountFilter narrows the account list.
type PortalAccountFilter struct {
	Limit, Offset int32
	Q             string
	Contact       *uuid.UUID
}

// PortalOrganization is the organization whose portal a customer uses.
type PortalOrganization struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// PortalMe is the signed-in customer. The internal ids are for the portal's
// own modules and never leave the server.
type PortalMe struct {
	AccountID    int64              `json:"-"`
	ContactID    int64              `json:"-"`
	CompanyID    *int64             `json:"-"`
	AccountUUID  uuid.UUID          `json:"-"`
	ContactUUID  uuid.UUID          `json:"-"`
	Name         string             `json:"name"`
	Email        string             `json:"email"`
	Role         string             `json:"role"`
	Organization PortalOrganization `json:"organization"`
}

// PortalSession is a new portal session; Token is shown once.
type PortalSession struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Account   PortalMe  `json:"account"`
}
