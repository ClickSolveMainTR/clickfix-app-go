package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Audit resources of the alarms about suspicious access (TMS-86).
const (
	AlertResource     = "work.alerts"
	AlertRuleResource = "work.alert_rules"
)

// Alarm rules.
const (
	AlertAuditExport = "audit_export"
	AlertAuditRead   = "audit_read"
	AlertMassGrant   = "mass_grant"
	AlertMassDelete  = "mass_delete"
	// AlertBrokenChain is about the log itself. It counts nothing and cannot be
	// changed.
	AlertBrokenChain = "broken_chain"
)

// Alarm errors.
var (
	ErrAlertNotFound     = errors.New("alarm not found")
	ErrAlertRuleNotFound = errors.New("no such alarm rule, or it cannot be changed")
)

// AlertPerson is who marked an alarm as reviewed.
type AlertPerson struct {
	UUID    uuid.UUID `json:"uuid"`
	Name    string    `json:"name"`
	Surname string    `json:"surname"`
}

// Alert is one alarm.
type Alert struct {
	UUID uuid.UUID `json:"uuid"`
	Rule string    `json:"rule"`
	// Actor is who did it; nil for broken_chain, as are the four fields about
	// the counted records.
	Actor    *AuditActor `json:"actor"`
	Count    int64       `json:"event_count"`
	FirstSeq *int64      `json:"first_seq"`
	LastSeq  *int64      `json:"last_seq"`
	FirstAt  *time.Time  `json:"first_at"`
	LastAt   *time.Time  `json:"last_at"`
	// BrokenSeq is where the chain does not hold; only for broken_chain.
	BrokenSeq      *int64       `json:"broken_seq"`
	CreatedAt      time.Time    `json:"created_at"`
	AcknowledgedAt *time.Time   `json:"acknowledged_at"`
	AcknowledgedBy *AlertPerson `json:"acknowledged_by"`
}

// AlertRule is a rule as it applies to the organization. The numbers are nil
// for broken_chain.
type AlertRule struct {
	Rule                 string `json:"rule"`
	Enabled              bool   `json:"enabled"`
	Threshold            *int32 `json:"threshold"`
	WindowMinutes        *int32 `json:"window_minutes"`
	DefaultThreshold     *int32 `json:"default_threshold"`
	DefaultWindowMinutes *int32 `json:"default_window_minutes"`
}

// AlertRuleInput replaces a rule; every field is required.
type AlertRuleInput struct {
	Enabled       *bool `json:"enabled"`
	Threshold     *int  `json:"threshold"`
	WindowMinutes *int  `json:"window_minutes"`
}
