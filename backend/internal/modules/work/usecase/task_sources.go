package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Source threads of a task: a work channel or a team chat thread.
const (
	sourceChannel = "channel"
	sourceChat    = "chat"
)

// readsThread tells whether the user reads the thread a message is in: a work
// channel by its scope, a team chat thread by membership.
func (s *Tasks) readsThread(ctx context.Context, org, user int64, kind string, thread uuid.UUID, member bool) (bool, error) {
	if kind != sourceChannel {
		return member, nil
	}
	q := s.projects.q
	ch, err := q.GetWorkChannelByUUID(ctx, db.GetWorkChannelByUUIDParams{OrganizationID: org, Uuid: thread})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return NewChannels(nil, q, s.projects.check).reads(ctx, org, user, ch)
}

// sourceMessage is the message a new task is opened from. Somebody who does not
// read it learns no more than of a message that is not there.
func (s *Tasks) sourceMessage(ctx context.Context, org, user int64, message uuid.UUID) (int64, error) {
	missing := invalid("source_message_uuid", "not_found", "message not found")
	m, err := s.projects.q.GetWorkSourceMessage(ctx, db.GetWorkSourceMessageParams{OrganizationID: org, UserID: user, Uuid: message})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && m.Deleted {
		return 0, missing
	}
	if err != nil {
		return 0, err
	}
	ok, err := s.readsThread(ctx, org, user, m.Kind, m.ThreadUuid, m.IsMember)
	if err == nil && !ok {
		return 0, missing
	}
	return m.ID, err
}

// source is the way back to the conversation, for who reads it.
func (s *Tasks) source(ctx context.Context, org, user, task int64) (*model.TaskSource, error) {
	r, err := s.projects.q.GetWorkTaskSource(ctx, db.GetWorkTaskSourceParams{OrganizationID: org, UserID: user, TaskID: task})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ok, err := s.readsThread(ctx, org, user, r.Kind, r.ThreadUuid, r.IsMember)
	if err != nil || !ok {
		return nil, err
	}
	kind := sourceChat
	if r.Kind == sourceChannel {
		kind = sourceChannel
	}
	return &model.TaskSource{Kind: kind, ThreadUUID: r.ThreadUuid, MessageUUID: r.MessageUuid, Title: r.Title}, nil
}

// MessageTasks are the tasks opened from the messages that the user sees.
func (s *Tasks) MessageTasks(ctx context.Context, org, user int64, messages []string) ([]model.MessageTask, error) {
	if n := len(messages); n == 0 || n > model.MaxTaskCodes {
		return nil, invalid("messages", "invalid", fmt.Sprintf("1-%d messages", model.MaxTaskCodes))
	}
	ids := make([]uuid.UUID, len(messages))
	for i, raw := range messages {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, invalid("messages", "invalid", "messages are uuids")
		}
		ids[i] = id
	}
	rows, err := s.projects.q.ListWorkTasksByMessages(ctx, db.ListWorkTasksByMessagesParams{OrganizationID: org, MessageUuids: ids})
	if err != nil {
		return nil, err
	}
	out, projects := []model.MessageTask{}, map[int64]bool{}
	for _, r := range rows {
		ok, known := projects[r.ProjectID]
		if !known {
			if ok, err = seesAny(ctx, s.projects.check, org, user, object(r.ProjectID)); err != nil {
				return nil, err
			}
			projects[r.ProjectID] = ok
		}
		if !ok { // it may be dispatched to a department of theirs
			if ok, err = seesAny(ctx, s.projects.check, org, user, authz.Object{Type: authz.TypeTask, ID: r.ID}); err != nil {
				return nil, err
			}
		}
		if ok {
			out = append(out, model.MessageTask{MessageUUID: r.MessageUuid, TaskRef: model.TaskRef{UUID: r.Uuid, Code: taskCode(r.ProjectKey, r.Number), Title: r.Title}})
		}
	}
	return out, nil
}
