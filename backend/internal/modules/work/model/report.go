package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrReportDepartmentNotFound: the organization has no such department.
var ErrReportDepartmentNotFound = errors.New("department not found")

// ReportCategory is one status category (TMS-78). Points and Seconds are null
// when no project counted measures them; neither is turned into the other.
type ReportCategory struct {
	Category string `json:"category"`
	Tasks    int64  `json:"tasks"`
	Points   *int64 `json:"points"`
	Seconds  *int64 `json:"seconds"`
}

// ReportTotals are the numbers of a project or of several together.
type ReportTotals struct {
	Tasks   int64  `json:"tasks"`
	Points  *int64 `json:"points"`
	Seconds *int64 `json:"seconds"`
	// Categories are all five, in the order of the workflow.
	Categories []ReportCategory `json:"categories"`
	// RefreshedAt is when the oldest numbers counted here were written; null
	// before the first refresh.
	RefreshedAt *time.Time `json:"refreshed_at"`
}

// ProjectReport is the report of one project.
type ProjectReport struct {
	Project ProjectRef `json:"project"`
	// Measure is how the project estimates: none, story_points or time_tracking.
	Measure string `json:"measure"`
	ReportTotals
}

// DepartmentReport sums the projects a department owns that the caller sees.
type DepartmentReport struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
	ReportTotals
	Projects []ProjectReport `json:"projects"`
}

// Whose rows the workload of a dashboard holds.
const (
	WorkloadAll = "all"
	WorkloadOwn = "own"
)

// TrendDay is how many tasks were open and done on a day (UTC).
type TrendDay struct {
	Date string `json:"date"`
	Open int64  `json:"open"`
	Done int64  `json:"done"`
}

// SLACompliance is how the clocks of one metric ended. Percent is the share
// met, null when none ended.
type SLACompliance struct {
	Met      int64 `json:"met"`
	Breached int64 `json:"breached"`
	Percent  *int  `json:"percent"`
}

// DashboardSLA is the SLA compliance of the requests counted.
type DashboardSLA struct {
	FirstResponse SLACompliance `json:"first_response"`
	Resolution    SLACompliance `json:"resolution"`
}

// WorkloadRow is the unfinished work of a person; User is null for the tasks
// nobody has.
type WorkloadRow struct {
	User       *UserRef `json:"user"`
	Open       int64    `json:"open"`
	InProgress int64    `json:"in_progress"`
	Overdue    int64    `json:"overdue"`
	Points     int64    `json:"points"`
}

// Dashboard is what a dashboard shows besides the report (TMS-79).
type Dashboard struct {
	Days  int          `json:"days"`
	Trend []TrendDay   `json:"trend"`
	SLA   DashboardSLA `json:"sla"`
	// WorkloadScope is all for who manages the project or department.
	WorkloadScope string        `json:"workload_scope"`
	Workload      []WorkloadRow `json:"workload"`
}
