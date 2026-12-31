package usecase

import (
	"context"
	"log/slog"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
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
