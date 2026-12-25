package model

// Estimation measures (TMS-30): what a task needs before it can be closed.
// Time tracking asks for at least one finished time entry (TMS-31).
const (
	MeasureNone         = "none"
	MeasureStoryPoints  = "story_points"
	MeasureTimeTracking = "time_tracking"
)

// Estimation is the default of a department; Measure is null when unset.
type Estimation struct {
	Measure   *string `json:"measure"`
	CanManage bool    `json:"can_manage"`
}

// EstimationInput sets the default of a department; null removes it.
type EstimationInput struct {
	Measure *string `json:"measure"`
}
