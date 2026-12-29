package model

import "github.com/google/uuid"

// Kinds of calendar items (TMS-35).
const (
	CalendarTask      = "task"
	CalendarSprint    = "sprint"
	CalendarMilestone = "milestone"
)

// CalendarItem is something of a project that has a date. A task and a
// milestone are on one day, so StartDate equals EndDate; EndDate is inclusive.
type CalendarItem struct {
	Kind        string    `json:"kind"`
	UUID        uuid.UUID `json:"uuid"`
	ProjectUUID uuid.UUID `json:"project_uuid"`
	ProjectName string    `json:"project_name"`
	// Code is set for tasks only.
	Code      string `json:"code"`
	Title     string `json:"title"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	// Done: a finished task, a closed sprint or a completed milestone.
	Done bool `json:"done"`
}

// Calendar is what falls into a range of days.
type Calendar struct {
	Items []CalendarItem `json:"items"`
	// Truncated says that not every task of the range is here.
	Truncated bool `json:"truncated"`
}
