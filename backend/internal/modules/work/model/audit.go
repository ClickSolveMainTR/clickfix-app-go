package model

import (
	"time"

	"github.com/google/uuid"
)

// AuditActor is who made a change. The name is read from the account now, not
// from the log. UUID is empty for agents, the system and deleted portal
// accounts.
type AuditActor struct {
	Type    string     `json:"type"`
	UUID    *uuid.UUID `json:"uuid"`
	Email   string     `json:"email"`
	Name    string     `json:"name"`
	Surname string     `json:"surname"`
}

// AuditEvent is one record of the append-only audit log (TMS-11).
type AuditEvent struct {
	UUID             uuid.UUID      `json:"uuid"`
	Seq              int64          `json:"seq"`
	Actor            AuditActor     `json:"actor"`
	ImpersonatorUUID *uuid.UUID     `json:"impersonator_uuid"`
	ViaSupport       bool           `json:"via_support"`
	Client           string         `json:"client"`
	RequestID        string         `json:"request_id"`
	Action           string         `json:"action"`
	Resource         string         `json:"resource"`
	ResourceUUID     *uuid.UUID     `json:"resource_uuid"`
	Payload          map[string]any `json:"payload"`
	Hash             string         `json:"hash"`
	CreatedAt        time.Time      `json:"created_at"`
}

// AuditFilter narrows the audit log (TMS-81); the zero value is everything.
type AuditFilter struct {
	// Actors are users.
	Actors    []uuid.UUID
	Resources []string
	Actions   []string
	// From is included, To is not.
	From, To *time.Time
	// HideReads leaves out the records about reading the log itself.
	HideReads bool
	// MaxSeq leaves out newer records, so pages do not move while reading adds
	// records.
	MaxSeq *int64
}

// AuditFacet is a resource with the actions recorded for it.
type AuditFacet struct {
	Resource string   `json:"resource"`
	Actions  []string `json:"actions"`
}

// AuditVerification is the result of checking the hash chain.
type AuditVerification struct {
	Valid   bool  `json:"valid"`
	Checked int64 `json:"checked"`
	HeadSeq int64 `json:"head_seq"`
	// BrokenSeq is the first number where the chain does not hold.
	BrokenSeq *int64 `json:"broken_seq"`
}
