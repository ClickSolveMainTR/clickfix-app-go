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
