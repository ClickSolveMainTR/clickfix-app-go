package usecase

import (
	"context"
	"errors"
	"io"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/chatfiles"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	attachmentsmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// WithFiles sets where the files of channel messages are kept (TMS-41).
func (s *Channels) WithFiles(f chatfiles.Store) *Channels {
	s.files = f
	return s
}

func (s *Channels) addFiles(ctx context.Context, org int64, messages []model.ChannelMessage) error {
	ids := make([]uuid.UUID, len(messages))
	for i, m := range messages {
		ids[i] = m.UUID
	}
	files, err := chatfiles.List(ctx, s.q, org, ids)
	if err != nil {
		return err
	}
	for i := range messages {
		messages[i].Files = files[messages[i].UUID]
	}
	return nil
}

// fileTarget returns the channel and a live message of it, for somebody who
// reads the channel.
func (s *Channels) fileTarget(ctx context.Context, org, user int64, channelUUID, messageUUID uuid.UUID) (db.GetWorkChannelByUUIDRow, int64, error) {
	ch, err := s.loadChannel(ctx, org, user, channelUUID)
	if err != nil {
		return ch, 0, err
	}
	m, err := s.q.GetWorkChannelMessageByUUID(ctx, db.GetWorkChannelMessageByUUIDParams{OrganizationID: org, ThreadID: ch.ThreadID, Uuid: messageUUID})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && m.DeletedAt.Valid {
		return ch, 0, model.ErrMessageNotFound
	}
	return ch, m.SenderID, err
}

// MayAttach tells whether the user may add a file to the message, and how
// large it may be. It is asked before the body is read.
func (s *Channels) MayAttach(ctx context.Context, org, user int64, channelUUID, messageUUID uuid.UUID) (int64, error) {
	ch, sender, err := s.fileTarget(ctx, org, user, channelUUID, messageUUID)
	switch {
	case err != nil:
		return 0, err
	case sender != user:
		return 0, model.ErrMessageForbidden
	}
	if err := s.mayWrite(ctx, org, user, ch); err != nil {
		return 0, err
	}
	return s.files.MaxFileBytes(ctx, org)
}

// Attach adds a file to the sender's own message. An infected file is kept in
// quarantine: it is returned together with chatfiles.ErrQuarantined.
func (s *Channels) Attach(ctx context.Context, org orgctx.Scope, user int64, channelUUID, messageUUID uuid.UUID, filename, contentType string, body io.Reader) (chatfiles.File, error) {
	if _, err := s.MayAttach(ctx, org.ID, user, channelUUID, messageUUID); err != nil {
		return chatfiles.File{}, err
	}
	ch, err := s.loadChannel(ctx, org.ID, user, channelUUID)
	if err != nil {
		return chatfiles.File{}, err
	}
	file, scanErr := chatfiles.Add(ctx, s.q, s.files, org, user, messageUUID, filename, contentType, body)
	if scanErr != nil && !errors.Is(scanErr, chatfiles.ErrQuarantined) {
		return chatfiles.File{}, scanErr
	}
	action := "attachment_added"
	if scanErr != nil {
		action = "attachment_quarantined"
	}
	err = s.withTx(ctx, func(q *db.Queries) error {
		if err := enqueueChannelEvent(ctx, q, events.WorkChannelMessageUpdated, org.ID, user, ch.ID, ch.ThreadUuid, &messageUUID, ""); err != nil {
			return err
		}
		return auditChannel(ctx, q, org.ID, user, action, ch.ThreadUuid, map[string]any{
			"message_uuid": messageUUID.String(), "attachment_uuid": file.UUID.String(),
		})
	})
	if err != nil {
		return chatfiles.File{}, err
	}
	return file, scanErr
}

// FileURL returns a short-lived link to a file of a channel the user reads.
func (s *Channels) FileURL(ctx context.Context, org, user int64, channelUUID, messageUUID, file uuid.UUID) (attachmentsmodel.SignedURL, error) {
	if _, _, err := s.fileTarget(ctx, org, user, channelUUID, messageUUID); err != nil {
		return attachmentsmodel.SignedURL{}, err
	}
	return chatfiles.URL(ctx, s.q, s.files, org, messageUUID, file)
}
