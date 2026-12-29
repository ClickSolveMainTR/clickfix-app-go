package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrMonitorNotFound: no such link on the project, or no such monitor.
	ErrMonitorNotFound = errors.New("monitor not found")
	// ErrMonitorTaken: the monitor is already linked.
	ErrMonitorTaken = errors.New("monitor is already linked")
)

// Providers of a monitor of an environment (TMS-57).
const (
	MonitorClickFix   = "clickfix"
	MonitorUptimeKuma = "uptime_kuma"
)

// EnvironmentMonitor watches an environment of a project.
type EnvironmentMonitor struct {
	UUID        uuid.UUID `json:"uuid"`
	Environment uuid.UUID `json:"environment_uuid"`
	Provider    string    `json:"provider"`
	Name        string    `json:"name"`
	// MonitorUUID is set for a monitor of ClickFix.
	MonitorUUID *uuid.UUID `json:"monitor_uuid"`
	// Up is the last check; null while nothing is known.
	Up        *bool      `json:"up"`
	CheckedAt *time.Time `json:"checked_at"`
}

// EnvironmentMonitorInput links a monitor: monitor_uuid for clickfix, the
// name of the monitor in Uptime Kuma for uptime_kuma.
type EnvironmentMonitorInput struct {
	Provider    string     `json:"provider"`
	MonitorUUID *uuid.UUID `json:"monitor_uuid"`
	Name        string     `json:"name"`
}

// MonitorOption is a monitor of ClickFix that can be linked.
type MonitorOption struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
	URL  string    `json:"url"`
}

// ErrUptimeSignature: unknown webhook or wrong secret; both answer alike.
var ErrUptimeSignature = errors.New("invalid webhook secret")

// UptimeSecretHeader carries the secret; Uptime Kuma sends it as an
// additional header of its webhook notification.
const UptimeSecretHeader = "X-Webhook-Secret"

// UptimeWebhook is where Uptime Kuma of a project reports to (TMS-58).
type UptimeWebhook struct {
	UUID           uuid.UUID  `json:"uuid"`
	LastDeliveryAt *time.Time `json:"last_delivery_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// NewUptimeWebhook is the answer to creating: the only time the secret is shown.
type NewUptimeWebhook struct {
	UptimeWebhook
	Secret string `json:"secret"`
}

// MonitorEvent is a change of the state of a monitor.
type MonitorEvent struct {
	UUID        uuid.UUID `json:"uuid"`
	Monitor     uuid.UUID `json:"monitor_uuid"`
	Environment uuid.UUID `json:"environment_uuid"`
	Name        string    `json:"name"`
	Up          bool      `json:"up"`
	Message     string    `json:"message"`
	OccurredAt  time.Time `json:"occurred_at"`
}

// OutageSetting: outages of the project open a request (TMS-59).
type OutageSetting struct {
	InboxUUID   uuid.UUID `json:"inbox_uuid"`
	InboxName   string    `json:"inbox_name"`
	ContactUUID uuid.UUID `json:"contact_uuid"`
	ContactName string    `json:"contact_name"`
}

// OutageSettingInput turns outage requests on.
type OutageSettingInput struct {
	InboxUUID   uuid.UUID `json:"inbox_uuid"`
	ContactUUID uuid.UUID `json:"contact_uuid"`
}
