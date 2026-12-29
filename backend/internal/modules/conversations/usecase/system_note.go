package usecase

import (
	"context"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
)

// SystemNote adds a private note that no person wrote (TMS-59). after runs in
// the same transaction; its error undoes the note.
func (s *Service) SystemNote(ctx context.Context, org, convID int64, content string, after func(ctx context.Context, tx *repository.Tx) error) error {
	var conv db.Conversation
	var msg db.Message
	err := s.store.InTx(ctx, func(ctx context.Context, tx *repository.Tx) error {
		c, err := tx.Q.GetConversationByID(ctx, db.GetConversationByIDParams{OrganizationID: org, ID: convID})
		if err != nil {
			return notFound(err)
		}
		conv = c
		app, err := tx.AppendMessage(ctx, SystemNoteMessage(org, convID, content, s.now()))
		if err != nil {
			return err
		}
		msg = app.Message
		if after == nil {
			return nil
		}
		return after(ctx, tx)
	})
	if err != nil {
		return err
	}
	s.publishTimeline(ctx, org, conv, []db.Message{msg})
	return nil
}

// SystemNoteMessage is the note of SystemNote, for a caller that already holds
// the transaction of a new conversation.
func SystemNoteMessage(org, convID int64, content string, at time.Time) repository.NewMessage {
	return repository.NewMessage{
		OrganizationID: org, ConversationID: convID, Direction: model.DirectionInternal, SenderType: model.SenderSystem,
		Kind: model.KindNote, Content: content, Private: true, At: at,
	}
}
