package usecase

import (
	"context"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
)

// AIJobFinished tells the conversation's audience that an AI agent job
// finished (CF-246), so an open composer shows the draft without a page
// reload. Best effort: a missing conversation or notifier publishes nothing.
func (s *Service) AIJobFinished(ctx context.Context, org, conversationID int64) {
	if s.notifier == nil {
		return
	}
	conv, err := s.store.Q().GetConversationByID(ctx, db.GetConversationByIDParams{OrganizationID: org, ID: conversationID})
	if err != nil {
		s.log.Warn("ai_job_live_lookup_failed", "org", org, "conversation_id", conversationID, "error", err)
		return
	}
	s.notify(ctx, org, model.LiveEvent{Type: model.EventAIJobFinished, ConversationUUID: conv.Uuid})
}

// AITyping shows the customer a typing indicator while the AI agent prepares
// its answer (CF-262), on channels that have one. Best effort; the answer
// itself (or the channel's own timeout) ends it.
func (s *Service) AITyping(ctx context.Context, org, conversationID int64) {
	if s.instances == nil {
		return
	}
	conv, err := s.store.Q().GetConversationByID(ctx, db.GetConversationByIDParams{OrganizationID: org, ID: conversationID})
	if err != nil || !conv.ChannelInstanceID.Valid {
		return
	}
	inst, adapter, err := s.instances.Instance(ctx, org, conv.ChannelInstanceID.Int64)
	if err != nil || inst.Status != "active" {
		return
	}
	typer, ok := adapter.(channels.Typer)
	if !ok {
		return
	}
	to, err := s.recipient(ctx, org, conv, inst)
	if err != nil {
		return
	}
	if err := typer.SendTyping(ctx, inst, to, true); err != nil {
		s.log.Warn("ai_typing_failed", "org", org, "conversation_id", conversationID, "error", err)
	}
}
