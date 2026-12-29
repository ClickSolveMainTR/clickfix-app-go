package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// BreakGlassResource is the audit resource of break-glass access.
const BreakGlassResource = "work.break_glass"

// Break-glass errors.
var (
	// ErrBreakGlassNotFound is unknown access, or that of somebody else.
	ErrBreakGlassNotFound = errors.New("break-glass access not found")
	// ErrBreakGlassActive: the person has open access; it cannot be extended.
	ErrBreakGlassActive = errors.New("break-glass access is already open; end it first")
	// ErrBreakGlassForbidden: somebody works in the name of another person, or
	// is not a member.
	ErrBreakGlassForbidden = errors.New("break-glass access is opened by the organization's own members, in their own session")
)

// BreakGlassInput opens break-glass access (TMS-13). Without duration_minutes
// it lasts an hour.
type BreakGlassInput struct {
	Reason          string `json:"reason"`
	DurationMinutes *int   `json:"duration_minutes"`
}

// BreakGlassPerson is who opened or ended the access.
type BreakGlassPerson struct {
	UUID    uuid.UUID `json:"uuid"`
	Name    string    `json:"name"`
	Surname string    `json:"surname"`
}

// BreakGlass is one use of break-glass access.
type BreakGlass struct {
	UUID   uuid.UUID        `json:"uuid"`
	User   BreakGlassPerson `json:"user"`
	Reason string           `json:"reason"`
	// Status is active, expired or revoked.
	Status    string            `json:"status"`
	StartsAt  time.Time         `json:"starts_at"`
	ExpiresAt time.Time         `json:"expires_at"`
	RevokedAt *time.Time        `json:"revoked_at"`
	RevokedBy *BreakGlassPerson `json:"revoked_by"`
}
