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

// Kinds of an estimate suggestion (TMS-75).
const (
	EstimateStoryPoints = "story_points"
	EstimateTime        = "time"
)

// Reasons why there is no suggestion.
const (
	// EstimateNoHistory: too few finished tasks with a value.
	EstimateNoHistory = "not_enough_history"
	// EstimateNoSimilar: none of them is like the new task.
	EstimateNoSimilar = "no_similar"
)

// EstimateInput is the task somebody is about to create.
type EstimateInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// EstimateSuggestion is what similar finished tasks say about a new one. Only
// the value of its kind is set; both are null when Reason is.
type EstimateSuggestion struct {
	Kind        string `json:"kind"`
	StoryPoints *int16 `json:"story_points"`
	// Seconds is the time worked on the task by everybody together.
	Seconds *int64        `json:"seconds"`
	Similar []SimilarTask `json:"similar"`
	Reason  *string       `json:"reason"`
}

// SimilarTask is a finished task a suggestion rests on, with what it has.
type SimilarTask struct {
	TaskRef
	StoryPoints *int16 `json:"story_points"`
	Seconds     *int64 `json:"seconds"`
}
