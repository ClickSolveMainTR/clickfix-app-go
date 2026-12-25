package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// PrivacyResource is the activity resource of privacy notices (TMS-82).
const PrivacyResource = "work.privacy_notices"

// Audiences of a privacy notice.
const (
	PrivacyEmployee = "employee"
	PrivacyCustomer = "customer"
)

// Privacy notice errors.
var (
	ErrPrivacyNoticeNotFound = errors.New("privacy notice not found")
	// ErrPrivacyNoticeSuperseded: a newer version was published meanwhile.
	ErrPrivacyNoticeSuperseded = errors.New("a newer version of the notice was published")
	// ErrPrivacyOnBehalf: support staff and impersonators cannot read a notice
	// for somebody else.
	ErrPrivacyOnBehalf = errors.New("only the person can confirm that they read the notice")
)

// PrivacyNotice is one published version.
type PrivacyNotice struct {
	UUID        uuid.UUID `json:"uuid"`
	Audience    string    `json:"audience"`
	Version     int32     `json:"version"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	PublishedAt time.Time `json:"published_at"`
}

// PrivacyNoticeStats is a version with its readers. Only the current version
// has people who still have to read it.
type PrivacyNoticeStats struct {
	PrivacyNotice
	ReadCount   int64 `json:"read_count"`
	UnreadCount int64 `json:"unread_count"`
}

// PrivacyNoticeInput publishes a new version.
type PrivacyNoticeInput struct {
	Audience string `json:"audience"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// OwnPrivacyNotice is the current notice for the caller. Notice is nil when
// the organization has published none.
type OwnPrivacyNotice struct {
	Notice *PrivacyNotice `json:"notice"`
	ReadAt *time.Time     `json:"read_at"`
	// MustRead: the caller has not read it and may confirm it.
	MustRead bool `json:"must_read"`
}

// PrivacyPerson is somebody a notice is for. Name and Email are empty when the
// account was deleted.
type PrivacyPerson struct {
	UUID   uuid.UUID  `json:"uuid"`
	Name   string     `json:"name"`
	Email  string     `json:"email"`
	ReadAt *time.Time `json:"read_at"`
}

// PrivacyInventoryItem says which personal data a table holds. The values are
// codes; the clients have the texts.
type PrivacyInventoryItem struct {
	Table      string   `json:"table"`
	Columns    []string `json:"columns"`
	Subjects   []string `json:"subjects"`
	Purpose    string   `json:"purpose"`
	LegalBasis string   `json:"legal_basis"`
}

// PrivacyInventory is the personal data inventory of work management.
type PrivacyInventory struct {
	Items []PrivacyInventoryItem `json:"items"`
	// WithoutPersonalData are the other tables of the module.
	WithoutPersonalData []string `json:"without_personal_data"`
}
