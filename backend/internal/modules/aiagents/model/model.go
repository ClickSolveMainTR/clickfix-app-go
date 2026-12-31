// Package model defines organization AI agent policies and structured results.
package model

import (
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
)

var ErrInvalid = errors.New("aiagents: invalid input")
var ErrConflict = errors.New("aiagents: conflicting state")

// Config is the organization's AI agent policy. The agent has no schedule
// of its own (CF-198): BusinessHoursOnly limits it to the organization's
// working hours, which the SLA module's schedule defines.
type Config struct {
	Mode          string   `json:"mode"`
	TriageEnabled bool     `json:"triage_enabled"`
	Persona       string   `json:"persona"`
	Channels      []string `json:"channels"`
	Categories    []string `json:"categories"`
	Locale        string   `json:"locale"`
	// BusinessHoursOnly: outside the organization's working hours the agent
	// hands off instead of answering (false: around the clock).
	BusinessHoursOnly bool     `json:"business_hours_only"`
	Confidence        float64  `json:"confidence_threshold"`
	HandoffKeywords   []string `json:"handoff_keywords"`
	// OwnerRule is a column, not a setting: an operator turns it on (MCF-15).
	OwnerRule bool `json:"-"`
	// ReplyWaitLimit is how many seconds a customer who keeps writing waits
	// at most (MCF-7): past it the answer being prepared is sent although a
	// newer message arrived. Read it through ReplyWaitSeconds.
	ReplyWaitLimit int32 `json:"reply_wait_limit_seconds"`
}

// The bounds of ReplyWaitLimit and its default.
const (
	DefaultReplyWaitLimit = 60
	minReplyWaitLimit     = 10
	maxReplyWaitLimit     = 600
)

// ReplyWaitSeconds is the wait limit that applies: a config stored before the
// field existed, or a value out of bounds, gets the default.
func (c Config) ReplyWaitSeconds() int32 {
	if c.ReplyWaitLimit < minReplyWaitLimit || c.ReplyWaitLimit > maxReplyWaitLimit {
		return DefaultReplyWaitLimit
	}
	return c.ReplyWaitLimit
}

func DefaultConfig() Config {
	return Config{Mode: "off", Locale: "tr", Confidence: 0.85, Channels: []string{}, Categories: []string{}, HandoffKeywords: []string{"insan", "temsilci", "human", "agent"}, ReplyWaitLimit: DefaultReplyWaitLimit}
}
func (c Config) Validate() error {
	if !slices.Contains([]string{"off", "summary", "draft", "autonomous"}, c.Mode) || len(c.Persona) > 3000 || len(c.Channels) > 20 || len(c.Categories) > 50 || len(c.HandoffKeywords) > 30 {
		return ErrInvalid
	}
	if c.Locale != "tr" && c.Locale != "en" {
		return ErrInvalid
	}
	if c.Confidence < 0.5 || c.Confidence > 1 {
		return ErrInvalid
	}
	for _, value := range append(append(append([]string{}, c.Channels...), c.Categories...), c.HandoffKeywords...) {
		if len(value) == 0 || len(value) > 100 {
			return ErrInvalid
		}
	}
	return nil
}

// Handoff reasons of an inactive agent (CF-243): the run log and the
// conversation's AI jobs tell a channel left out of the agent's scope apart
// from a message outside working hours.
const (
	ReasonChannelNotEnabled    = "Channel not enabled for AI agent"
	ReasonOutsideBusinessHours = "Outside business hours"
)

// Outcomes of a reply job (CF-262). They are stable: the panel translates
// them and the resolution query reads the two chat reasons.
const (
	ReasonAnswered      = "Grounded automatic reply queued"
	ReasonQuestion      = "Question sent to the customer"
	ReasonCourtesy      = "Courtesy reply sent"
	ReasonPartial       = "Answered in part; a person does the rest"
	ReasonNeedsPerson   = "The request needs a person"
	ReasonNoSource      = "No public source answers the question"
	ReasonLowConfidence = "Low confidence"
	ReasonUnsendable    = "The answer carried a masked personal value"
	ReasonUnavailable   = "AI unavailable"
	ReasonUsageLimit    = "AI credits or limit exhausted"
	ReasonPolicyOff     = "AI is turned off for the organization"
	ReasonGuard         = "Blocked by the safety guard"
	ReasonInvalid       = "Invalid answer"
	ReasonSuperseded    = "A newer customer message is answered instead"
	ReasonCategory      = "Category requires human review"
	ReasonDepartmentOff = "AI agent is turned off for this department"
)

// HandoffNoticeSent ends the reason of a handoff after which the customer
// got the handoff notice (CF-244), so the run log tells a silent handoff
// apart from one the customer heard about.
const HandoffNoticeSent = "; handoff notice sent"

// Active reports whether the agent handles channel now. open is the
// organization's working-hours state (businesshours.Source); it only
// matters with BusinessHoursOnly.
func (c Config) Active(channel string, open bool) bool {
	return c.InactiveReason(channel, open) == ""
}

// InactiveReason is why the agent does not handle channel now, or "" when
// it does (see Active).
func (c Config) InactiveReason(channel string, open bool) string {
	if !slices.Contains(c.Channels, channel) {
		return ReasonChannelNotEnabled
	}
	if !open && c.BusinessHoursOnly {
		return ReasonOutsideBusinessHours
	}
	return ""
}

type Triage struct {
	SuggestedAssignee    *uuid.UUID          `json:"suggested_assignee_uuid,omitempty"`
	SimilarConversations []ConversationMatch `json:"similar_conversations"`
	OpenIssues           []IssueMatch        `json:"open_issues"`
	Language             string              `json:"language"`
	Intent               string              `json:"intent"`
	Category             string              `json:"category"`
	Sentiment            string              `json:"sentiment"`
	Urgency              string              `json:"urgency"`
	Priority             string              `json:"priority"`
	Summary              string              `json:"summary"`
	Tags                 []string            `json:"suggested_tags"`
	Team                 string              `json:"suggested_team"`
	Confidence           float64             `json:"confidence"`
}

type Reply struct {
	Text       string      `json:"reply"`
	Summary    string      `json:"summary"`
	Confidence float64     `json:"confidence"`
	Handoff    bool        `json:"handoff"`
	Citations  []uuid.UUID `json:"citation_ids"`
	// Need, NextStep and HandoffReason brief the teammate who takes over
	// (MCF-16): what the customer needs, what to do next and why the AI
	// stopped. Internal: they never go to the customer. Empty when no model
	// wrote them.
	Need          string `json:"need,omitempty"`
	NextStep      string `json:"next_step,omitempty"`
	HandoffReason string `json:"handoff_reason,omitempty"`
	// UnitUUID is the knowledge unit that answered without a generation
	// call, Memory the cache outcome ("exact" or "semantic"; CF-216).
	UnitUUID *uuid.UUID `json:"unit_uuid,omitempty"`
	Memory   string     `json:"memory,omitempty"`
}

type CopilotInput struct {
	Operation string `json:"operation"`
	Text      string `json:"text"`
	Locale    string `json:"locale"`
	Tone      string `json:"tone"`
}

type ConversationMatch struct {
	UUID    uuid.UUID `json:"uuid"`
	Subject string    `json:"subject"`
	Status  string    `json:"status"`
	Score   float32   `json:"score"`
}
type IssueMatch struct {
	UUID  uuid.UUID `json:"uuid"`
	Title string    `json:"title"`
	Score float64   `json:"score"`
}

// Outcome groups of a reply job for the panel (CF-263).
const (
	OutcomeRunning  = "running"
	OutcomeAnswered = "answered"
	OutcomeAsked    = "asked"
	OutcomePartial  = "partial"
	OutcomeHandoff  = "handoff"
	OutcomeDraft    = "draft"
	// OutcomeFailed: the AI could not work at all (provider, credits, policy).
	OutcomeFailed = "failed"
	// OutcomeUninvolved: the agent was not supposed to answer (a person has
	// the conversation, the channel or the hour is out of its scope).
	OutcomeUninvolved = "uninvolved"
)

// outcomes maps a stored job reason to its stable code and group. Older
// reasons stay listed so the history keeps its meaning.
var outcomes = map[string][2]string{
	ReasonAnswered:             {"answered", OutcomeAnswered},
	ReasonCourtesy:             {"courtesy", OutcomeAnswered},
	ReasonQuestion:             {"question", OutcomeAsked},
	ReasonPartial:              {"partial", OutcomePartial},
	ReasonNeedsPerson:          {"needs_person", OutcomeHandoff},
	ReasonNoSource:             {"no_source", OutcomeHandoff},
	ReasonLowConfidence:        {"low_confidence", OutcomeHandoff},
	ReasonUnsendable:           {"masked_value", OutcomeHandoff},
	ReasonGuard:                {"guard", OutcomeHandoff},
	ReasonCategory:             {"category", OutcomeHandoff},
	ReasonInvalid:              {"invalid_answer", OutcomeFailed},
	ReasonUnavailable:          {"unavailable", OutcomeFailed},
	ReasonUsageLimit:           {"credits", OutcomeFailed},
	ReasonPolicyOff:            {"policy_off", OutcomeFailed},
	ReasonDepartmentOff:        {"department_off", OutcomeUninvolved},
	ReasonChannelNotEnabled:    {"channel_off", OutcomeUninvolved},
	ReasonOutsideBusinessHours: {"outside_hours", OutcomeUninvolved},
	ReasonSuperseded:           {"superseded", OutcomeUninvolved},

	"Customer requested a human":                                      {"person_requested", OutcomeHandoff},
	"Human owns the conversation or conversation is closed":           {"person_owns", OutcomeUninvolved},
	"Human public reply exists in this conversation":                  {"person_owns", OutcomeUninvolved},
	"AI agent is turned off for this widget":                          {"widget_off", OutcomeUninvolved},
	"Policy changed during generation":                                {"settings_changed", OutcomeHandoff},
	"Delivery unavailable":                                            {"not_delivered", OutcomeHandoff},
	"Human intervened, channel window closed or delivery unavailable": {"not_delivered", OutcomeHandoff},
	"Agent review required":                                           {"draft_ready", OutcomeDraft},
	"Interrupted execution; review AI run before retrying":            {"interrupted", OutcomeFailed},
	"Low confidence or insufficient public sources":                   {"not_sure", OutcomeHandoff},
	"AI unavailable, guard rejected, or credits exhausted":            {"unavailable", OutcomeFailed},
	"Outside configured channels or business hours":                   {"channel_off", OutcomeUninvolved},
}

// Outcome is the stable reason code and the outcome group of a job, and
// whether the customer got the handoff notice.
func Outcome(status, reason string) (code, outcome string, notified bool) {
	reason, notified = strings.CutSuffix(reason, HandoffNoticeSent)
	if status == "running" {
		return "running", OutcomeRunning, false
	}
	if known, ok := outcomes[reason]; ok {
		return known[0], known[1], notified
	}
	switch status {
	case "completed":
		return "answered", OutcomeAnswered, notified
	case "draft":
		return "draft_ready", OutcomeDraft, notified
	case "skipped":
		return "other", OutcomeUninvolved, notified
	case "unknown":
		return "interrupted", OutcomeFailed, notified
	}
	return "other", OutcomeHandoff, notified
}
