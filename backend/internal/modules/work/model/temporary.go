package model

import (
	"errors"
	"time"
)

// ErrPermanentAccess: a temporary role would replace a permanent one.
var ErrPermanentAccess = errors.New("the access is permanent; remove it first to give temporary access")

// Temporary asks for access with an end (TMS-12). Without starts_at it starts
// now, without expires_at it lasts seven days.
type Temporary struct {
	StartsAt  *time.Time `json:"starts_at"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// RoleInput is the optional body of a role grant.
type RoleInput struct {
	Temporary *Temporary `json:"temporary"`
}
