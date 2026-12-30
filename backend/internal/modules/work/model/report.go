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
