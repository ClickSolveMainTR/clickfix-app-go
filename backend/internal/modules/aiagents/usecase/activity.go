package usecase

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// States of the customer-facing AI, the first that applies wins (CF-263).
const (
	StatePolicyOff    = "policy_off"
	StateOff          = "off"
	StateSummary      = "summary"
	StateNoChannels   = "no_channels"
	StateFailing      = "failing"
	StateDraft        = "draft"
	StateOutsideHours = "outside_hours"
	StateLive         = "live"
)

const (
	activityWindow = 24 * time.Hour
	// activityHistory is how many of the newest jobs are read to find out
	// since when the AI fails; activityItems of them are returned.
	activityHistory = 200
	activityItems   = 20
	// failingAfter consecutive failures are an outage, not a hiccup.
	failingAfter = 3
)

// ActivityItem is one customer message the agent looked at.
type ActivityItem struct {
	UUID               uuid.UUID `json:"uuid"`
	ConversationUUID   uuid.UUID `json:"conversation_uuid"`
	ConversationNumber int64     `json:"conversation_number"`
	ChannelType        string    `json:"channel_type"`
	// Summary is masked: it never holds the raw message.
	Summary    string     `json:"summary"`
	Outcome    string     `json:"outcome"`
	ReasonCode string     `json:"reason_code"`
	Notified   bool       `json:"customer_notified"`
	Seconds    float64    `json:"seconds"`
	RunUUID    *uuid.UUID `json:"run_uuid"`
	CreatedAt  time.Time  `json:"created_at"`
}

// ActivityReport is the AI status page: one state, what happened in the last
// 24 hours, and the newest messages with the reason of their outcome.
type ActivityReport struct {
	State string `json:"state"`
	// FailingSince and FailingCode are set with StateFailing.
	FailingSince  *time.Time     `json:"failing_since"`
	FailingCode   string         `json:"failing_code"`
	Since         time.Time      `json:"since"`
	Outcomes      map[string]int `json:"outcomes"`
	Reasons       map[string]int `json:"reasons"`
	MedianSeconds float64        `json:"median_seconds"`
	Items         []ActivityItem `json:"items"`
}

// Activity reports whether the customer-facing AI works and what it did.
func (s *Service) Activity(ctx context.Context, org int64) (out ActivityReport, err error) {
	out = ActivityReport{Since: s.Now().Add(-activityWindow), Outcomes: map[string]int{}, Reasons: map[string]int{}, Items: []ActivityItem{}}
	rows, err := s.Repo.Q.AIAgentRecentReplies(ctx, db.AIAgentRecentRepliesParams{OrganizationID: org, Limit: activityHistory})
	if err != nil {
		return out, err
	}
	failures, healthy := 0, false
	for i, row := range rows {
		item := ActivityItem{
			UUID: row.Uuid, ConversationUUID: row.ConversationUuid, ConversationNumber: row.ConversationNumber, ChannelType: row.ChannelType,
			Summary: clipInput(row.Summary, 300), Seconds: row.Seconds, CreatedAt: row.CreatedAt.Time,
		}
		if row.RunUuid.Valid {
			run := uuid.UUID(row.RunUuid.Bytes)
			item.RunUUID = &run
		}
		item.ReasonCode, item.Outcome, item.Notified = model.Outcome(row.Status, row.Reason)
		if i < activityItems {
			out.Items = append(out.Items, item)
		}
		// Failures count back to the last message the AI did handle. One it
		// was not asked to handle says nothing about it.
		switch {
		case healthy || item.Outcome == model.OutcomeUninvolved || item.Outcome == model.OutcomeRunning || item.ReasonCode == "person_requested":
		case item.Outcome == model.OutcomeFailed:
			failures++
			since := item.CreatedAt
			out.FailingSince = &since
			if out.FailingCode == "" {
				out.FailingCode = item.ReasonCode
			}
		default:
			healthy = true
		}
	}
	if failures < failingAfter {
		out.FailingSince, out.FailingCode = nil, ""
	}
	since := pgtype.Timestamptz{Time: out.Since, Valid: true}
	counts, err := s.Repo.Q.AIAgentReplyCounts(ctx, db.AIAgentReplyCountsParams{OrganizationID: org, Since: since})
	if err != nil {
		return out, err
	}
	for _, row := range counts {
		code, outcome, _ := model.Outcome(row.Status, row.Reason)
		out.Outcomes[outcome] += int(row.Total)
		out.Reasons[code] += int(row.Total)
	}
	if out.MedianSeconds, err = s.Repo.Q.AIAgentReplySeconds(ctx, db.AIAgentReplySecondsParams{OrganizationID: org, Since: since}); err != nil {
		return out, err
	}
	out.State, err = s.activityState(ctx, org, out.FailingSince != nil)
	return out, err
}

func (s *Service) activityState(ctx context.Context, org int64, failing bool) (string, error) {
	policy, err := s.Repo.Q.AIPolicy(ctx, org)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if !policy.Enabled {
		return StatePolicyOff, nil
	}
	cfg, _, err := s.Repo.Config(ctx, org)
	if err != nil {
		return "", err
	}
	switch cfg.Mode {
	case "off":
		return StateOff, nil
	case "summary":
		return StateSummary, nil
	}
	channels, err := s.Repo.Q.ListChannelInstances(ctx, db.ListChannelInstancesParams{OrganizationID: org})
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(channels, func(c db.ChannelInstance) bool {
		return (c.Status == "active" || c.Status == "error") && slices.Contains(cfg.Channels, c.ChannelType)
	}) {
		return StateNoChannels, nil
	}
	switch {
	case failing:
		return StateFailing, nil
	case cfg.Mode == "draft":
		return StateDraft, nil
	case cfg.BusinessHoursOnly && !s.open(ctx, org):
		return StateOutsideHours, nil
	}
	return StateLive, nil
}
