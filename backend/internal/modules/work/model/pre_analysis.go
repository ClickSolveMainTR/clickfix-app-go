package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// The pre-analysis of requests (CF-293).
var (
	ErrPreAnalysisDisabled = errors.New("the pre-analysis is turned off for this project")
	ErrPreAnalysisNotFound = errors.New("the request has no pre-analysis")
	ErrPreAnalysisRunning  = errors.New("the pre-analysis is being made")
)

// The states of a pre-analysis.
const (
	PreAnalysisPending  = "pending"
	PreAnalysisReady    = "ready"
	PreAnalysisFailed   = "failed"
	PreAnalysisRejected = "rejected"
)

// The reasons a pre-analysis has no content besides the AI error codes.
const (
	PreAnalysisNoText = "no_text"
	PreAnalysisError  = "error"
)

// PreAnalysisSettings say whether a project analyses its requests.
type PreAnalysisSettings struct {
	Enabled   bool `json:"enabled"`
	CanManage bool `json:"can_manage"`
}

// PreAnalysisSettingsInput turns the pre-analysis of a project on or off.
type PreAnalysisSettingsInput struct {
	Enabled *bool `json:"enabled"`
}

// PreAnalysisModule is the module of the code map it names.
type PreAnalysisModule struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}

// PreAnalysisEstimate is the estimate of TMS-75 for the request.
type PreAnalysisEstimate struct {
	Kind        string `json:"kind"`
	StoryPoints *int16 `json:"story_points"`
	Seconds     *int64 `json:"seconds"`
}

// PreAnalysis is the proposal AI wrote for a request. Its text comes from what
// a customer wrote: it is shown as text, never run.
type PreAnalysis struct {
	UUID   uuid.UUID `json:"uuid"`
	Status string    `json:"status"`
	// Reason tells why there is no content: an AI error code such as
	// WORK_AI_CUSTOMER_DATA_DISABLED, no_text or error.
	Reason      *string              `json:"reason"`
	Summary     string               `json:"summary"`
	Module      *PreAnalysisModule   `json:"module"`
	Files       []string             `json:"files"`
	Acceptance  []string             `json:"acceptance"`
	Questions   []string             `json:"questions"`
	Estimate    *PreAnalysisEstimate `json:"estimate"`
	Edited      bool                 `json:"edited"`
	GeneratedAt *time.Time           `json:"generated_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

// PreAnalysisOf is the pre-analysis of a request, if any, and what the caller
// may do with it.
type PreAnalysisOf struct {
	Enabled  bool         `json:"enabled"`
	Analysis *PreAnalysis `json:"analysis"`
	CanEdit  bool         `json:"can_edit"`
}

// PreAnalysisInput is what people change of a pre-analysis.
type PreAnalysisInput struct {
	Summary    string     `json:"summary"`
	ModuleUUID *uuid.UUID `json:"module_uuid"`
	Files      []string   `json:"files"`
	Acceptance []string   `json:"acceptance"`
	Questions  []string   `json:"questions"`
}

// TaskPreAnalysis is the pre-analysis of a request of a task.
type TaskPreAnalysis struct {
	Request  TaskRequest `json:"request"`
	Analysis PreAnalysis `json:"analysis"`
}

// TaskPreAnalyses are those of the requests of a task the caller sees.
type TaskPreAnalyses struct {
	Items []TaskPreAnalysis `json:"items"`
}
