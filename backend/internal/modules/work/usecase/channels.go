package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/chatfiles"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const maxChannelMessageBytes = 8000

var errChannelOpenRace = errors.New("channel open race")

// SubjectLabeler returns the visibility labels a user carries (e.g.
// "team:3#member", "department:2#member"). *authz.Service satisfies this.
type SubjectLabeler interface {
	SubjectLabels(ctx context.Context, orgID int64, subject authz.Subject) ([]string, error)
}

// Channels implements work management chat channels (TMS-39).
type Channels struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	check  authz.Checker
	labels SubjectLabeler
	files  chatfiles.Store
}

// NewChannels builds the Channels use case.
func NewChannels(pool *pgxpool.Pool, q *db.Queries, check authz.Checker) *Channels {
	labels, _ := check.(SubjectLabeler)
	return &Channels{pool: pool, q: q, check: check, labels: labels}
}

// List returns the channels the caller is a member of (department/team) or can view (project).
func (s *Channels) List(ctx context.Context, org, user int64, limit, offset int32) ([]model.Channel, int64, error) {
	deptIDs, teamIDs, err := s.memberScopeIDs(ctx, org, user)
	if err != nil {
		return nil, 0, err
	}
	projIDs, err := s.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return nil, 0, err
	}
	managed, err := s.managedScopes(ctx, org, user)
	if err != nil {
		return nil, 0, err
	}
	if len(deptIDs) == 0 && len(teamIDs) == 0 && len(projIDs) == 0 && managed.empty() {
		return []model.Channel{}, 0, nil
	}
	deptIDs = nonNilIDs(deptIDs)
	teamIDs = nonNilIDs(teamIDs)
	projIDs = nonNilIDs(projIDs)

	rows, err := s.q.ListWorkChannels(ctx, db.ListWorkChannelsParams{
		UserID:               user,
		OrganizationID:       org,
		DepartmentIds:        deptIDs,
		TeamIds:              teamIDs,
		ProjectIds:           projIDs,
		ManagedDepartmentIds: managed.departments,
		ManagedTeamIds:       managed.teams,
		ManagedProjectIds:    managed.projects,
		OffsetCount:          offset,
		LimitCount:           limit,
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkChannels(ctx, db.CountWorkChannelsParams{
		OrganizationID:       org,
		DepartmentIds:        deptIDs,
		TeamIds:              teamIDs,
		ProjectIds:           projIDs,
		ManagedDepartmentIds: managed.departments,
		ManagedTeamIds:       managed.teams,
		ManagedProjectIds:    managed.projects,
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.Channel, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.Channel{
			UUID:      r.Uuid,
			Scope:     r.Scope,
			ScopeUUID: r.ScopeUuid,
			ScopeName: r.ScopeName,
			Title:     r.Title,
			Unread:    r.Unread,
			CreatedAt: r.CreatedAt.Time,
			UpdatedAt: r.UpdatedAt.Time,

			Announcement: r.Announcement,
			CanPost:      !r.Announcement || managed.has(r.Scope, r.ScopeID),
		})
	}
	return out, total, nil
}

// ListAvailable returns every department/team the caller is a member of and
// every project the caller can view that does not have a channel yet.
func (s *Channels) ListAvailable(ctx context.Context, org, user int64) ([]model.AvailableChannelScope, error) {
	deptIDs, teamIDs, err := s.memberScopeIDs(ctx, org, user)
	if err != nil {
		return nil, err
	}
	projIDs, err := s.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return nil, err
	}
	managed, err := s.managedScopes(ctx, org, user)
	if err != nil {
		return nil, err
	}
	if len(deptIDs) == 0 && len(teamIDs) == 0 && len(projIDs) == 0 && managed.empty() {
		return []model.AvailableChannelScope{}, nil
	}
	rows, err := s.q.ListAvailableWorkChannelScopes(ctx, db.ListAvailableWorkChannelScopesParams{
		OrganizationID: org,
		DepartmentIds:  nonNilIDs(deptIDs),
		TeamIds:        nonNilIDs(teamIDs),
		ProjectIds:     nonNilIDs(projIDs),

		ManagedDepartmentIds: managed.departments,
		ManagedTeamIds:       managed.teams,
		ManagedProjectIds:    managed.projects,
	})
	if err != nil {
		return nil, err
	}
	out := make([]model.AvailableChannelScope, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.AvailableChannelScope{
			Scope: r.Scope,
			UUID:  r.Uuid,
			Name:  r.Name,

			Announcement: r.Announcement,
		})
	}
	return out, nil
}

// Open idempotently creates or returns the channel for a department, team, or project.
// Returns created=true when a new channel was created.
func (s *Channels) Open(ctx context.Context, org, user int64, in model.OpenChannelInput) (model.Channel, bool, error) {
	if in.UUID == uuid.Nil {
		return model.Channel{}, false, invalid("uuid", "required", "uuid is required")
	}
	switch in.Scope {
	case authz.TypeDepartment, authz.TypeTeam, authz.TypeProject:
	default:
		return model.Channel{}, false, invalid("scope", "invalid", "must be department, team, or project")
	}

	targetID, title, err := s.resolveAndAuthorizeScope(ctx, org, user, in.Scope, in.UUID, in.Announcement)
	if err != nil {
		return model.Channel{}, false, err
	}

	if existing, found, err := s.findByScope(ctx, org, in.Scope, targetID, in.Announcement); err != nil {
		return model.Channel{}, false, err
	} else if found {
		return s.opened(ctx, org, user, existing, in, targetID, title)
	}

	var createdThread db.InternalThread
	var createdChannel db.WorkChannel
	err = s.withTx(ctx, func(q *db.Queries) error {
		var err error
		createdThread, err = q.CreateWorkChannelThread(ctx, db.CreateWorkChannelThreadParams{
			OrganizationID: org,
			Title:          title,
			CreatedBy:      user,
		})
		if err != nil {
			return err
		}
		switch in.Scope {
		case authz.TypeDepartment:
			createdChannel, err = q.InsertWorkChannelForDepartment(ctx, db.InsertWorkChannelForDepartmentParams{
				OrganizationID: org,
				ThreadID:       createdThread.ID,
				DepartmentID:   pgtype.Int8{Int64: targetID, Valid: true},
				Announcement:   in.Announcement,
			})
		case authz.TypeTeam:
			createdChannel, err = q.InsertWorkChannelForTeam(ctx, db.InsertWorkChannelForTeamParams{
				OrganizationID: org,
				ThreadID:       createdThread.ID,
				TeamID:         pgtype.Int8{Int64: targetID, Valid: true},
				Announcement:   in.Announcement,
			})
		case authz.TypeProject:
			createdChannel, err = q.InsertWorkChannelForProject(ctx, db.InsertWorkChannelForProjectParams{
				OrganizationID: org,
				ThreadID:       createdThread.ID,
				ProjectID:      pgtype.Int8{Int64: targetID, Valid: true},
				Announcement:   in.Announcement,
			})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return errChannelOpenRace
		}
		if err != nil {
			return err
		}
		if err := enqueueChannelEvent(ctx, q, events.WorkChannelCreated, org, user, createdChannel.ID, createdThread.Uuid, nil, ""); err != nil {
			return err
		}
		return auditChannel(ctx, q, org, user, "created", createdThread.Uuid, map[string]any{
			"scope":      in.Scope,
			"scope_uuid": in.UUID.String(),

			"announcement": in.Announcement,
		})
	})
	if errors.Is(err, errChannelOpenRace) {
		existing, found, findErr := s.findByScope(ctx, org, in.Scope, targetID, in.Announcement)
		if findErr != nil {
			return model.Channel{}, false, findErr
		}
		if !found {
			return model.Channel{}, false, model.ErrChannelNotFound
		}
		return s.opened(ctx, org, user, existing, in, targetID, title)
	}
	if err != nil {
		return model.Channel{}, false, err
	}
	return model.Channel{
		UUID:      createdThread.Uuid,
		Scope:     in.Scope,
		ScopeUUID: in.UUID,
		ScopeName: title,
		Title:     createdThread.Title,
		Unread:    0,
		CreatedAt: createdThread.CreatedAt.Time,
		UpdatedAt: createdThread.UpdatedAt.Time,

		Announcement: in.Announcement,
		CanPost:      true,
	}, true, nil
}

// ListMessages returns newest-first paged messages for a channel.
func (s *Channels) ListMessages(ctx context.Context, org, user int64, channelUUID uuid.UUID, limit, offset int32) ([]model.ChannelMessage, int64, error) {
	ch, err := s.loadChannel(ctx, org, user, channelUUID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListWorkChannelMessages(ctx, db.ListWorkChannelMessagesParams{
		OrganizationID: org,
		ThreadID:       ch.ThreadID,
		OffsetCount:    offset,
		LimitCount:     limit,
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkChannelMessages(ctx, db.CountWorkChannelMessagesParams{
		OrganizationID: org,
		ThreadID:       ch.ThreadID,
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.ChannelMessage, 0, len(rows))
	for _, r := range rows {
		msg := model.ChannelMessage{
			UUID:       r.Uuid,
			Body:       r.Body,
			SenderUUID: r.SenderUuid,
			ClientID:   r.ClientID,
			IsAI:       r.IsAi,
			CreatedAt:  r.CreatedAt.Time,
			ReplyCount: r.ReplyCount,
			Deleted:    r.DeletedAt.Valid,
		}
		if r.EditedAt.Valid {
			t := r.EditedAt.Time
			msg.EditedAt = &t
		}
		out = append(out, msg)
	}
	if err := s.addFiles(ctx, org, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// ListReplies returns the replies of one message, newest first (TMS-40).
func (s *Channels) ListReplies(ctx context.Context, org, user int64, channelUUID, messageUUID uuid.UUID, limit, offset int32) ([]model.ChannelMessage, int64, error) {
	ch, err := s.loadChannel(ctx, org, user, channelUUID)
	if err != nil {
		return nil, 0, err
	}
	root, err := s.q.GetWorkChannelRootMessage(ctx, db.GetWorkChannelRootMessageParams{OrganizationID: org, ThreadID: ch.ThreadID, Uuid: messageUUID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, model.ErrMessageNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListWorkChannelReplies(ctx, db.ListWorkChannelRepliesParams{
		OrganizationID: org, ThreadID: ch.ThreadID, ParentID: root.ID, LimitCount: limit, OffsetCount: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkChannelReplies(ctx, db.CountWorkChannelRepliesParams{OrganizationID: org, ThreadID: ch.ThreadID, ParentID: root.ID})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.ChannelMessage, 0, len(rows))
	for _, r := range rows {
		msg := model.ChannelMessage{UUID: r.Uuid, Body: r.Body, SenderUUID: r.SenderUuid, ClientID: r.ClientID, IsAI: r.IsAi, CreatedAt: r.CreatedAt.Time}
		if r.EditedAt.Valid {
			t := r.EditedAt.Time
			msg.EditedAt = &t
		}
		out = append(out, msg)
	}
	if err := s.addFiles(ctx, org, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// PostMessage posts a message to a channel with client_id idempotency.
func (s *Channels) PostMessage(ctx context.Context, org, user int64, channelUUID uuid.UUID, in model.PostChannelMessageInput) (model.ChannelMessage, error) {
	if err := validateMessageBody(in.Body); err != nil {
		return model.ChannelMessage{}, err
	}
	if in.ClientID == uuid.Nil {
		return model.ChannelMessage{}, invalid("client_id", "required", "client_id is required")
	}
	ch, err := s.loadChannel(ctx, org, user, channelUUID)
	if err != nil {
		return model.ChannelMessage{}, err
	}
	if err := s.mayWrite(ctx, org, user, ch); err != nil {
		return model.ChannelMessage{}, err
	}

	var row db.PostWorkChannelMessageRow
	var sender db.User
	err = s.withTx(ctx, func(q *db.Queries) error {
		var err error
		var parent pgtype.Int8
		if in.ParentUUID != nil {
			root, err := q.GetWorkChannelRootMessage(ctx, db.GetWorkChannelRootMessageParams{OrganizationID: org, ThreadID: ch.ThreadID, Uuid: *in.ParentUUID})
			if errors.Is(err, pgx.ErrNoRows) || err == nil && root.DeletedAt.Valid {
				return model.ErrMessageNotFound
			}
			if err != nil {
				return err
			}
			parent = pgtype.Int8{Int64: root.ID, Valid: true}
		}
		row, err = q.PostWorkChannelMessage(ctx, db.PostWorkChannelMessageParams{
			OrganizationID: org,
			ThreadID:       ch.ThreadID,
			SenderID:       user,
			Body:           in.Body,
			ClientID:       in.ClientID,
			ParentID:       parent,
		})
		if err != nil {
			return err
		}
		if row.SenderID != user || row.DeletedAt.Valid || row.Body != in.Body || row.IsAi || row.ParentID != parent {
			return model.ErrMessageConflict
		}
		sender, err = q.GetUserByID(ctx, user)
		if err != nil {
			return err
		}
		if err := q.TouchWorkChannelThread(ctx, db.TouchWorkChannelThreadParams{
			OrganizationID: org,
			ID:             ch.ThreadID,
		}); err != nil {
			return err
		}
		if err := enqueueChannelEvent(ctx, q, events.WorkChannelMessageCreated, org, user, ch.ID, ch.ThreadUuid, &row.Uuid, row.Uuid.String()); err != nil {
			return err
		}
		return auditChannel(ctx, q, org, user, "message_created", ch.ThreadUuid, map[string]any{
			"message_uuid": row.Uuid.String(),
		})
	})
	if err != nil {
		return model.ChannelMessage{}, err
	}
	msg := model.ChannelMessage{
		UUID:       row.Uuid,
		Body:       row.Body,
		SenderUUID: sender.Uuid,
		ClientID:   row.ClientID,
		IsAI:       row.IsAi,
		CreatedAt:  row.CreatedAt.Time,
	}
	if row.EditedAt.Valid {
		t := row.EditedAt.Time
		msg.EditedAt = &t
	}
	return msg, nil
}

// EditMessage edits the caller's own message in a channel.
func (s *Channels) EditMessage(ctx context.Context, org, user int64, channelUUID, messageUUID uuid.UUID, in model.EditChannelMessageInput) (model.ChannelMessage, error) {
	if err := validateMessageBody(in.Body); err != nil {
		return model.ChannelMessage{}, err
	}
	ch, err := s.loadChannel(ctx, org, user, channelUUID)
	if err != nil {
		return model.ChannelMessage{}, err
	}
	if err := s.mayWrite(ctx, org, user, ch); err != nil {
		return model.ChannelMessage{}, err
	}

	var updated db.InternalMessage
	var sender db.User
	err = s.withTx(ctx, func(q *db.Queries) error {
		cur, err := q.GetWorkChannelMessageByUUID(ctx, db.GetWorkChannelMessageByUUIDParams{
			OrganizationID: org,
			ThreadID:       ch.ThreadID,
			Uuid:           messageUUID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrMessageNotFound
		}
		if err != nil {
			return err
		}
		if cur.SenderID != user {
			return model.ErrMessageForbidden
		}
		updated, err = q.EditWorkChannelMessage(ctx, db.EditWorkChannelMessageParams{
			Body:           in.Body,
			OrganizationID: org,
			ThreadID:       ch.ThreadID,
			Uuid:           messageUUID,
			SenderID:       user,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrMessageNotFound
		}
		if err != nil {
			return err
		}
		sender, err = q.GetUserByID(ctx, user)
		if err != nil {
			return err
		}
		if err := q.TouchWorkChannelThread(ctx, db.TouchWorkChannelThreadParams{
			OrganizationID: org,
			ID:             ch.ThreadID,
		}); err != nil {
			return err
		}
		if err := enqueueChannelEvent(ctx, q, events.WorkChannelMessageUpdated, org, user, ch.ID, ch.ThreadUuid, &updated.Uuid, ""); err != nil {
			return err
		}
		return auditChannel(ctx, q, org, user, "message_updated", ch.ThreadUuid, map[string]any{
			"message_uuid": updated.Uuid.String(),
		})
	})
	if err != nil {
		return model.ChannelMessage{}, err
	}
	msg := model.ChannelMessage{
		UUID:       updated.Uuid,
		Body:       updated.Body,
		SenderUUID: sender.Uuid,
		ClientID:   updated.ClientID,
		IsAI:       updated.IsAi,
		CreatedAt:  updated.CreatedAt.Time,
	}
	if updated.EditedAt.Valid {
		t := updated.EditedAt.Time
		msg.EditedAt = &t
	}
	return msg, nil
}

// DeleteMessage soft-deletes the caller's own message in a channel.
func (s *Channels) DeleteMessage(ctx context.Context, org, user int64, channelUUID, messageUUID uuid.UUID) error {
	ch, err := s.loadChannel(ctx, org, user, channelUUID)
	if err != nil {
		return err
	}
	var files []db.Attachment
	err = s.withTx(ctx, func(q *db.Queries) error {
		cur, err := q.GetWorkChannelMessageByUUID(ctx, db.GetWorkChannelMessageByUUIDParams{
			OrganizationID: org,
			ThreadID:       ch.ThreadID,
			Uuid:           messageUUID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrMessageNotFound
		}
		if err != nil {
			return err
		}
		if cur.SenderID != user {
			return model.ErrMessageForbidden
		}
		deleted, err := q.DeleteWorkChannelMessage(ctx, db.DeleteWorkChannelMessageParams{
			OrganizationID: org,
			ThreadID:       ch.ThreadID,
			Uuid:           messageUUID,
			SenderID:       user,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrMessageNotFound
		}
		if err != nil {
			return err
		}
		if files, err = q.DeleteChatFiles(ctx, db.DeleteChatFilesParams{OrganizationID: org, MessageUuids: []uuid.UUID{messageUUID}}); err != nil {
			return err
		}
		if err := enqueueChannelEvent(ctx, q, events.WorkChannelMessageDeleted, org, user, ch.ID, ch.ThreadUuid, &deleted.Uuid, ""); err != nil {
			return err
		}
		return auditChannel(ctx, q, org, user, "message_deleted", ch.ThreadUuid, map[string]any{
			"message_uuid": deleted.Uuid.String(),
		})
	})
	if err != nil {
		return err
	}
	if s.files != nil {
		s.files.RemoveBytes(context.WithoutCancel(ctx), files...)
	}
	return nil
}

// MarkRead records the caller's read marker on a channel.
func (s *Channels) MarkRead(ctx context.Context, org, user int64, channelUUID uuid.UUID) error {
	ch, err := s.loadChannel(ctx, org, user, channelUUID)
	if err != nil {
		return err
	}
	return s.q.MarkWorkChannelRead(ctx, db.MarkWorkChannelReadParams{
		OrganizationID: org,
		ThreadID:       ch.ThreadID,
		UserID:         user,
	})
}

func (s *Channels) loadChannel(ctx context.Context, org, user int64, channelUUID uuid.UUID) (db.GetWorkChannelByUUIDRow, error) {
	ch, err := s.q.GetWorkChannelByUUID(ctx, db.GetWorkChannelByUUIDParams{
		OrganizationID: org,
		Uuid:           channelUUID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ch, model.ErrChannelNotFound
	}
	if err != nil {
		return ch, err
	}
	ok, err := s.reads(ctx, org, user, ch)
	if err != nil {
		return ch, err
	}
	if !ok {
		return ch, model.ErrChannelNotFound
	}
	return ch, nil
}

// reads tells whether the user reads the channel: a member of its department or
// team, a viewer of its project and, for announcements, a manager of the scope.
func (s *Channels) reads(ctx context.Context, org, user int64, ch db.GetWorkChannelByUUIDRow) (bool, error) {
	var ok bool
	var err error
	switch {
	case ch.DepartmentID.Valid:
		ok, err = s.isScopeMember(ctx, org, user, authz.TypeDepartment, ch.DepartmentID.Int64)
	case ch.TeamID.Valid:
		ok, err = s.isScopeMember(ctx, org, user, authz.TypeTeam, ch.TeamID.Int64)
	case ch.ProjectID.Valid:
		ok, err = s.check.Check(ctx, org, authz.User(user), authz.CanView, authz.Object{Type: authz.TypeProject, ID: ch.ProjectID.Int64})
	default:
		return false, nil
	}
	if err != nil || ok || !ch.Announcement {
		return ok, err
	}
	scopeType, scopeID := channelScope(ch)
	return s.manages(ctx, org, user, scopeType, scopeID)
}

func (s *Channels) resolveAndAuthorizeScope(ctx context.Context, org, user int64, scope string, scopeUUID uuid.UUID, announcement bool) (int64, string, error) {
	var id int64
	var title string
	var ok bool

	switch scope {
	case authz.TypeDepartment:
		d, err := s.q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: scopeUUID})
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "", model.ErrChannelNotFound
		}
		if err != nil {
			return 0, "", err
		}
		id, title = d.ID, d.Name
		ok, err = s.isScopeMember(ctx, org, user, authz.TypeDepartment, d.ID)
		if err != nil {
			return 0, "", err
		}
	case authz.TypeTeam:
		t, err := s.q.GetTeamByUUID(ctx, db.GetTeamByUUIDParams{OrganizationID: org, Uuid: scopeUUID})
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "", model.ErrChannelNotFound
		}
		if err != nil {
			return 0, "", err
		}
		id, title = t.ID, t.Name
		ok, err = s.isScopeMember(ctx, org, user, authz.TypeTeam, t.ID)
		if err != nil {
			return 0, "", err
		}
	case authz.TypeProject:
		p, err := s.q.GetWorkProjectByUUID(ctx, db.GetWorkProjectByUUIDParams{OrganizationID: org, Uuid: scopeUUID})
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "", model.ErrChannelNotFound
		}
		if err != nil {
			return 0, "", err
		}
		id, title = p.ID, p.Name
		ok, err = s.check.Check(ctx, org, authz.User(user), authz.CanView, authz.Object{Type: authz.TypeProject, ID: p.ID})
		if err != nil {
			return 0, "", err
		}
	default:
		return 0, "", model.ErrChannelNotFound
	}

	// Only a manager opens the announcement channel. A reader learns that they
	// may not, somebody else learns nothing about the scope.
	if announcement {
		manages, err := s.manages(ctx, org, user, scope, id)
		if err != nil {
			return 0, "", err
		}
		if manages {
			return id, title, nil
		}
		if ok {
			return 0, "", model.ErrAnnouncementReadOnly
		}
	}
	if !ok {
		return 0, "", model.ErrChannelNotFound
	}
	return id, title, nil
}

func (s *Channels) isScopeMember(ctx context.Context, org, user int64, scopeType string, scopeID int64) (bool, error) {
	if s.labels == nil {
		return false, fmt.Errorf("%w: subject labeler not configured", authz.ErrInvalid)
	}
	labels, err := s.labels.SubjectLabels(ctx, org, authz.User(user))
	if err != nil {
		return false, err
	}
	return slices.Contains(labels, fmt.Sprintf("%s:%d#%s", scopeType, scopeID, authz.Member)), nil
}

func (s *Channels) memberScopeIDs(ctx context.Context, org, user int64) (deptIDs, teamIDs []int64, err error) {
	if s.labels == nil {
		return nil, nil, fmt.Errorf("%w: subject labeler not configured", authz.ErrInvalid)
	}
	labels, err := s.labels.SubjectLabels(ctx, org, authz.User(user))
	if err != nil {
		return nil, nil, err
	}
	for _, lbl := range labels {
		rest, ok := strings.CutSuffix(lbl, "#"+authz.Member)
		if !ok {
			continue
		}
		if raw, ok := strings.CutPrefix(rest, authz.TypeDepartment+":"); ok {
			if id, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil {
				deptIDs = append(deptIDs, id)
			}
		} else if raw, ok := strings.CutPrefix(rest, authz.TypeTeam+":"); ok {
			if id, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil {
				teamIDs = append(teamIDs, id)
			}
		}
	}
	return deptIDs, teamIDs, nil
}

type channelRow struct {
	ThreadUuid      uuid.UUID
	Title           string
	ThreadCreatedAt pgtype.Timestamptz
	ThreadUpdatedAt pgtype.Timestamptz
}

func (s *Channels) findByScope(ctx context.Context, org int64, scope string, targetID int64, announcement bool) (channelRow, bool, error) {
	switch scope {
	case authz.TypeDepartment:
		r, err := s.q.GetWorkChannelByDepartment(ctx, db.GetWorkChannelByDepartmentParams{
			OrganizationID: org,
			DepartmentID:   pgtype.Int8{Int64: targetID, Valid: true},
			Announcement:   announcement,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return channelRow{}, false, nil
		}
		if err != nil {
			return channelRow{}, false, err
		}
		return channelRow{ThreadUuid: r.ThreadUuid, Title: r.Title, ThreadCreatedAt: r.ThreadCreatedAt, ThreadUpdatedAt: r.ThreadUpdatedAt}, true, nil
	case authz.TypeTeam:
		r, err := s.q.GetWorkChannelByTeam(ctx, db.GetWorkChannelByTeamParams{
			OrganizationID: org,
			TeamID:         pgtype.Int8{Int64: targetID, Valid: true},
			Announcement:   announcement,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return channelRow{}, false, nil
		}
		if err != nil {
			return channelRow{}, false, err
		}
		return channelRow{ThreadUuid: r.ThreadUuid, Title: r.Title, ThreadCreatedAt: r.ThreadCreatedAt, ThreadUpdatedAt: r.ThreadUpdatedAt}, true, nil
	case authz.TypeProject:
		r, err := s.q.GetWorkChannelByProject(ctx, db.GetWorkChannelByProjectParams{
			OrganizationID: org,
			ProjectID:      pgtype.Int8{Int64: targetID, Valid: true},
			Announcement:   announcement,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return channelRow{}, false, nil
		}
		if err != nil {
			return channelRow{}, false, err
		}
		return channelRow{ThreadUuid: r.ThreadUuid, Title: r.Title, ThreadCreatedAt: r.ThreadCreatedAt, ThreadUpdatedAt: r.ThreadUpdatedAt}, true, nil
	default:
		return channelRow{}, false, nil
	}
}

func (s *Channels) toChannel(r channelRow, scope string, scopeUUID uuid.UUID, scopeName string) model.Channel {
	return model.Channel{
		UUID:      r.ThreadUuid,
		Scope:     scope,
		ScopeUUID: scopeUUID,
		ScopeName: scopeName,
		Title:     r.Title,
		Unread:    0,
		CreatedAt: r.ThreadCreatedAt.Time,
		UpdatedAt: r.ThreadUpdatedAt.Time,
	}
}

func (s *Channels) withTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func validateMessageBody(body string) error {
	if strings.TrimSpace(body) == "" {
		return invalid("body", "required", "body is required")
	}
	if len(body) > maxChannelMessageBytes || !utf8.ValidString(body) {
		return invalid("body", "invalid", fmt.Sprintf("body must be valid UTF-8 and at most %d bytes", maxChannelMessageBytes))
	}
	return nil
}

func nonNilIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

func enqueueChannelEvent(ctx context.Context, q *db.Queries, name string, org, user, channelID int64, channelUUID uuid.UUID, messageUUID *uuid.UUID, idempotencyKey string) error {
	ev, err := events.NewDomain(name, org, events.WorkPayload{
		EntityUUID:  channelUUID,
		MessageUUID: messageUUID,
	})
	if err != nil {
		return err
	}
	if user > 0 {
		ev = ev.WithActor(user)
	}
	ev = ev.WithEntity("work_channel", &channelID, &channelUUID)
	if idempotencyKey != "" {
		ev = ev.WithIdempotencyKey(idempotencyKey)
	}
	return outbox.EnqueueQueries(ctx, q, ev)
}

func auditChannel(ctx context.Context, q *db.Queries, org, user int64, action string, channelUUID uuid.UUID, payload map[string]any) error {
	return audit.Append(ctx, q, org, audit.Entry{
		Actor:        audit.User(user),
		Action:       model.ChannelResource + "." + action,
		Resource:     model.ChannelResource,
		ResourceUUID: channelUUID,
		Payload:      payload,
	})
}

// opened answers Open with a channel that was already there.
func (s *Channels) opened(ctx context.Context, org, user int64, r channelRow, in model.OpenChannelInput, scopeID int64, name string) (model.Channel, bool, error) {
	out := s.toChannel(r, in.Scope, in.UUID, name)
	out.Announcement, out.CanPost = in.Announcement, true
	if in.Announcement {
		ok, err := s.manages(ctx, org, user, in.Scope, scopeID)
		if err != nil {
			return model.Channel{}, false, err
		}
		out.CanPost = ok
	}
	return out, false, nil
}

func channelScope(ch db.GetWorkChannelByUUIDRow) (string, int64) {
	switch {
	case ch.DepartmentID.Valid:
		return authz.TypeDepartment, ch.DepartmentID.Int64
	case ch.TeamID.Valid:
		return authz.TypeTeam, ch.TeamID.Int64
	default:
		return authz.TypeProject, ch.ProjectID.Int64
	}
}

func (s *Channels) manages(ctx context.Context, org, user int64, scopeType string, scopeID int64) (bool, error) {
	return s.check.Check(ctx, org, authz.User(user), authz.CanManage, authz.Object{Type: scopeType, ID: scopeID})
}

// mayWrite refuses a closed channel, and an announcement channel to everybody
// but the managers of its scope.
func (s *Channels) mayWrite(ctx context.Context, org, user int64, ch db.GetWorkChannelByUUIDRow) error {
	if ch.ClosedAt.Valid {
		return model.ErrChannelClosed
	}
	if !ch.Announcement {
		return nil
	}
	scopeType, scopeID := channelScope(ch)
	ok, err := s.manages(ctx, org, user, scopeType, scopeID)
	if err == nil && !ok {
		return model.ErrAnnouncementReadOnly
	}
	return err
}

type scopeIDs struct{ departments, teams, projects []int64 }

func (m scopeIDs) empty() bool { return len(m.departments)+len(m.teams)+len(m.projects) == 0 }

func (m scopeIDs) has(scopeType string, id int64) bool {
	switch scopeType {
	case authz.TypeDepartment:
		return slices.Contains(m.departments, id)
	case authz.TypeTeam:
		return slices.Contains(m.teams, id)
	default:
		return slices.Contains(m.projects, id)
	}
}

// managedScopes are the departments, teams and projects the user manages.
func (s *Channels) managedScopes(ctx context.Context, org, user int64) (scopeIDs, error) {
	var out scopeIDs
	for objectType, into := range map[string]*[]int64{
		authz.TypeDepartment: &out.departments, authz.TypeTeam: &out.teams, authz.TypeProject: &out.projects,
	} {
		ids, err := s.check.ListObjects(ctx, org, authz.User(user), authz.CanManage, objectType)
		if err != nil {
			return scopeIDs{}, err
		}
		*into = nonNilIDs(ids)
	}
	return out, nil
}
