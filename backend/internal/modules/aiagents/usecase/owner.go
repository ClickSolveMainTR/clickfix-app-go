package usecase

import (
	"context"
	"log/slog"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/ownership"
)

// checkOwner logs ai_owner_mismatch when the recorded owner would decide
// differently from the rule in use: silent when a person is assigned or ever
// wrote to the customer (MCF-14). It decides nothing. "recorded" is false for
// a conversation the backfill has not reached.
func (s *Service) checkOwner(ctx context.Context, org, conversationID int64) {
	c, err := s.Repo.Q.ConversationOwnerCheck(ctx, db.ConversationOwnerCheckParams{OrganizationID: org, ID: conversationID})
	if err != nil {
		slog.WarnContext(ctx, "ai_owner_check_failed", "organization", org, "error", err)
		return
	}
	if c.Status == "closed" || c.Status == "resolved" {
		return // silent either way
	}
	rule := c.Assigned || c.PersonWrote
	if owner := c.OwnerType == string(ownership.Human); owner != rule {
		slog.WarnContext(ctx, "ai_owner_mismatch", "organization", org, "conversation", c.Uuid,
			"owner", c.OwnerType, "recorded", c.Recorded, "rule_silent", rule, "assigned", c.Assigned, "person_wrote", c.PersonWrote, "at", "job")
	}
}

// personAnswers reports whether a person answers the open conversation, so
// that the AI stays silent (ownership.PersonAnswers).
func (s *Service) personAnswers(ctx context.Context, conv db.Conversation, cfg model.Config) (bool, error) {
	return ownership.PersonAnswers(cfg.OwnerRule, conv.OwnerChangedAt.Valid, ownership.Owner(conv.OwnerType), conv.AssigneeUserID.Valid, func() (bool, error) {
		return s.Repo.Q.AIAgentHumanSince(ctx, db.AIAgentHumanSinceParams{OrganizationID: conv.OrganizationID, ConversationID: conv.ID})
	})
}

// handedBackAt is when a teammate gave the conversation to the AI; zero when
// none did.
func handedBackAt(conv db.Conversation) time.Time {
	if conv.OwnerType == string(ownership.AI) && conv.OwnerChangedBy.Valid {
		return conv.OwnerChangedAt.Time
	}
	return time.Time{}
}

// waitingSince is when the AI got msg to answer: its arrival, or the moment
// the conversation was given to the AI when that is later. The limits on how
// long an answer may take count from here.
func waitingSince(msg db.Message, conv db.Conversation) time.Time {
	if at := handedBackAt(conv); at.After(msg.CreatedAt.Time) {
		return at
	}
	return msg.CreatedAt.Time
}
