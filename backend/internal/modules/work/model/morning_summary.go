package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// The morning summary (CF-296): what came at night, for the start of the day.

// ErrMorningSummaryDisabled is the summary of an organization that has it off.
var ErrMorningSummaryDisabled = errors.New("work: morning summary is off")

// MorningSummarySettings are an organization's settings; the hours are in its
// time zone.
type MorningSummarySettings struct {
	Enabled   bool   `json:"enabled"`
	StartHour int    `json:"start_hour"`
	EndHour   int    `json:"end_hour"`
	Timezone  string `json:"timezone"`
	CanManage bool   `json:"can_manage"`
}

// MorningSummarySettingsInput changes them; what is left out stays.
type MorningSummarySettingsInput struct {
	Enabled   *bool `json:"enabled"`
	StartHour *int  `json:"start_hour"`
	EndHour   *int  `json:"end_hour"`
}

// MorningSummaryProject is the project of a row.
type MorningSummaryProject struct {
	UUID    uuid.UUID `json:"uuid"`
	Name    string    `json:"name"`
	Private bool      `json:"private"`
}

// MorningSummaryAnalysis is the pre-analysis (CF-293) of a request.
type MorningSummaryAnalysis struct {
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	Questions  int    `json:"questions"`
	Acceptance int    `json:"acceptance"`
}

// MorningSummaryPullRequest is a pull request of a task of the request.
type MorningSummaryPullRequest struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	State string `json:"state"`
}

// MorningSummaryRequest is a request that came at night.
type MorningSummaryRequest struct {
	UUID         uuid.UUID                   `json:"uuid"`
	Number       int64                       `json:"number"`
	Subject      string                      `json:"subject"`
	CreatedAt    time.Time                   `json:"created_at"`
	Project      MorningSummaryProject       `json:"project"`
	Analysis     *MorningSummaryAnalysis     `json:"analysis"`
	PullRequests []MorningSummaryPullRequest `json:"pull_requests"`
	// NightAgent is the night agent's run on the request (CF-295), if any.
	NightAgent *MorningSummaryNightAgent `json:"night_agent"`
}

// MorningSummaryNightAgent is what the night agent did with a request.
type MorningSummaryNightAgent struct {
	Status         string `json:"status"`
	Reason         string `json:"reason,omitempty"`
	PullRequestURL string `json:"pull_request_url,omitempty"`
}

// MorningSummaryCounts are what the notification says.
type MorningSummaryCounts struct {
	Requests     int `json:"requests"`
	Ready        int `json:"ready"`
	Attention    int `json:"attention"`
	PullRequests int `json:"pull_requests"`
	Approvals    int `json:"approvals"`
}

// MorningSummary is the latest summary as the caller may see it now.
type MorningSummary struct {
	UUID        uuid.UUID               `json:"uuid"`
	Day         string                  `json:"day"`
	WindowStart time.Time               `json:"window_start"`
	WindowEnd   time.Time               `json:"window_end"`
	Timezone    string                  `json:"timezone"`
	Requests    []MorningSummaryRequest `json:"requests"`
	Counts      MorningSummaryCounts    `json:"counts"`
}

// MorningSummaryOf is the summary page: null before the first one.
type MorningSummaryOf struct {
	Enabled bool            `json:"enabled"`
	Summary *MorningSummary `json:"summary"`
}
