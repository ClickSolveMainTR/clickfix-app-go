package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	agentmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/ownership"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
)

// ErrAIUnavailable: the AI does not answer customers here, so a conversation
// cannot be given to it.
var ErrAIUnavailable = errors.New("conversations: the AI does not answer here")

// aiTakes reports whether the AI would answer conv if it were given to it.
func (s *Service) aiTakes(ctx context.Context, policy db.AiAgentConfig, conv db.Conversation) (bool, error) {
	if !policy.OwnerRule || !conv.ChannelInstanceID.Valid {
		return false, nil
	}
	cfg := agentmodel.DefaultConfig()
	if err := json.Unmarshal(policy.Config, &cfg); err != nil {
		return false, err
	}
	return cfg.Mode == "autonomous" && cfg.InactiveReason(conv.ChannelType, s.open(ctx, conv.OrganizationID)) == "", nil
}

func done(conv db.Conversation) bool {
	return conv.Status == model.StatusResolved || conv.Status == model.StatusClosed
}

// aiHolds reports whether the AI has the conversation and did not leave it
// to the team since.
func aiHolds(ctx context.Context, q *db.Queries, conv db.Conversation) (bool, error) {
	if conv.OwnerType != string(ownership.AI) {
		return false, nil
	}
	off, err := q.AIHandedOff(ctx, db.AIHandedOffParams{OrganizationID: conv.OrganizationID, ConversationID: conv.ID})
	return !off, err
}

// canHandToAI reports whether HandToAI would change something (MCF-15).
func (s *Service) canHandToAI(ctx context.Context, conv db.Conversation) (bool, error) {
	if done(conv) {
		return false, nil
	}
	q := s.store.Q()
	policy, err := q.AIAgentConfig(ctx, conv.OrganizationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	takes, err := s.aiTakes(ctx, policy, conv)
	if err != nil || !takes {
		return false, err
	}
	holds, err := aiHolds(ctx, q, conv)
	return !holds, err
}

// HandToAI gives a conversation to the AI (MCF-15): the assignee is removed,
// the team stays, and the customer's last message is answered now when
// nobody answered it. It does nothing while the AI already has it.
func (s *Service) HandToAI(ctx context.Context, orgID int64, actor Actor, id uuid.UUID) error {
	found, err := s.store.Q().GetConversationByUUID(ctx, db.GetConversationByUUIDParams{OrganizationID: orgID, Uuid: id})
	if err != nil {
		return notFound(err)
	}
	if err := s.mustSee(ctx, orgID, found.ID); err != nil {
		return err
	}
	var (
		conv     db.Conversation
		timeline []db.Message
	)
	err = s.store.InTx(ctx, func(ctx context.Context, tx *repository.Tx) error {
		// The locks in the order of PostAI.
		policy, err := tx.Q.AIAgentLockConfig(ctx, orgID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAIUnavailable
		}
		if err != nil {
			return err
		}
		if conv, err = tx.Q.LockConversation(ctx, db.LockConversationParams{OrganizationID: orgID, ID: found.ID}); err != nil {
			return err
		}
		if done(conv) {
			return fmt.Errorf("%w: a closed conversation cannot be given to the AI", ErrInvalid)
		}
		takes, err := s.aiTakes(ctx, policy, conv)
		if err != nil {
			return err
		}
		if !takes {
			return ErrAIUnavailable
		}
		if holds, err := aiHolds(ctx, tx.Q, conv); err != nil || holds {
			return err
		}
		if conv.AssigneeUserID.Valid {
			from := s.agentName(ctx, tx, conv.AssigneeUserID)
			if conv, err = tx.Q.UnassignConversation(ctx, db.UnassignConversationParams{OrganizationID: orgID, ID: conv.ID}); err != nil {
				return err
			}
			msg, err := s.timelineEvent(ctx, tx, orgID, conv.ID, actor, "assigned", from, "")
			if err != nil {
				return err
			}
			timeline = append(timeline, msg)
			if err := s.emit(ctx, tx, events.ConversationsAssigned, orgID, actor.ID, conv, map[string]any{"change": "assigned", "from": from, "to": ""}); err != nil {
				return err
			}
		}
		var owner []db.Message
		if conv, owner, err = tx.Own(ctx, conv, ownership.HandToAI, actor.ID); err != nil {
			return err
		}
		timeline = append(timeline, owner...)
		last, err := tx.Q.LatestUnansweredMessage(ctx, db.LatestUnansweredMessageParams{OrganizationID: orgID, ConversationID: conv.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // answered already: the AI waits for the next message
		}
		if err != nil {
			return err
		}
		if err := tx.Q.ArchiveReplyJob(ctx, db.ArchiveReplyJobParams{OrganizationID: orgID, MessageID: last.ID}); err != nil {
			return err
		}
		return s.emit(ctx, tx, events.ConversationsHandedToAI, orgID, actor.ID, conv, map[string]any{"message_uuid": last.Uuid.String()})
	})
	if err != nil {
		return notFound(err)
	}
	if len(timeline) > 0 {
		s.publishTimeline(ctx, orgID, conv, timeline)
		s.indexed(ctx, conv.Uuid, uuid.Nil, uuid.Nil)
	}
	return nil
}
