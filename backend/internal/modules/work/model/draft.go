package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// MaxDraftBytes bounds a stored draft. A description has at most 50 000
// characters; the rest is room for the history the format keeps.
const MaxDraftBytes = 4 << 20

// ErrDraftDenied is the answer to the collab service for a person who may not
// edit the text, whatever the reason.
var ErrDraftDenied = errors.New("no access to the draft")

// ErrDraftTooLarge is returned for a draft above MaxDraftBytes.
var ErrDraftTooLarge = errors.New("the draft is too large")

// DraftSession lets one person join the live draft of a description (TMS-37).
// With Enabled false live editing is not set up and the rest is empty.
type DraftSession struct {
	Enabled   bool       `json:"enabled"`
	URL       string     `json:"url"`
	Document  string     `json:"document"`
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// DraftPerson is who the collab service has let in.
type DraftPerson struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}
