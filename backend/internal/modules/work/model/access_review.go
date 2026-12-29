package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// AccessReviewResource is the audit resource of access reviews (TMS-88).
const AccessReviewResource = "work.access_reviews"

// Status of an access review.
const (
	ReviewOpen      = "open"
	ReviewCompleted = "completed"
	ReviewMissed    = "missed"
)

// Access review errors.
var (
	// ErrReviewNotFound is an unknown review, or one the caller may not do.
	ErrReviewNotFound = errors.New("access review not found")
	// ErrReviewForbidden: somebody reviews themselves while others could, or
	// acts for somebody else.
	ErrReviewForbidden = errors.New("access is reviewed by somebody else, in their own session")
	ErrReviewClosed    = errors.New("a newer review has replaced this one")
)

// AccessReviewSettingsInput turns the quarterly reviews on or off.
type AccessReviewSettingsInput struct {
	Enabled *bool `json:"enabled"`
}

// AccessReviewSettings says whether an organization has quarterly reviews.
type AccessReviewSettings struct {
	Enabled bool `json:"enabled"`
	// NextRunAt is the start of the next quarter while they are on.
	NextRunAt *time.Time `json:"next_run_at"`
}

// AccessReviewFilter narrows the list.
type AccessReviewFilter struct {
	Limit, Offset int32
	Status        string
}

// AccessReview is the review of the members of one department in one quarter.
type AccessReview struct {
	UUID uuid.UUID `json:"uuid"`
	// Department is null for the people who are in none.
	Department *AccessRef `json:"department"`
	// Period is the first day of the quarter.
	Period        string    `json:"period"`
	Status        string    `json:"status"`
	PeopleCount   int64     `json:"people_count"`
	ReviewedCount int64     `json:"reviewed_count"`
	CreatedAt     time.Time `json:"created_at"`
	DueAt         time.Time `json:"due_at"`
}

// AccessReviewPerson is one person of a review.
type AccessReviewPerson struct {
	User       UserRef    `json:"user"`
	ReviewedAt *time.Time `json:"reviewed_at"`
	ReviewedBy *UserRef   `json:"reviewed_by"`
	// CanReview is whether the caller may do it now.
	CanReview bool `json:"can_review"`
}

// AccessGrant is a role given to a person directly (TMS-88).
type AccessGrant struct {
	// Scope is the organization, department, team or project the role is on.
	Scope AccessRef `json:"scope"`
	// Role is viewer, editor, manager, or custom with CustomRole set.
	Role       string         `json:"role"`
	CustomRole *CustomRoleRef `json:"custom_role"`
	StartsAt   *time.Time     `json:"starts_at"`
	ExpiresAt  *time.Time     `json:"expires_at"`
	// CanRevoke is whether the caller may take it away.
	CanRevoke bool `json:"can_revoke"`
}
