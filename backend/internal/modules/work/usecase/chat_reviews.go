package usecase

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/chatfiles"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	attachmentsmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits of chat reviews; the database checks them too.
const (
	chatReviewHours    = 24
	maxChatReviewHours = 72
	maxChatReviewRange = 90 * 24 * time.Hour
)

// ChatReviews lets somebody read a work channel they are not in, once a second
// person has approved it (TMS-64). The routes ask for tenant.work.chat_review.
// Only the person who asked reads, and every read is in the audit log.
type ChatReviews struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	files chatfiles.Store
}

// NewChatReviews builds the use case.
func NewChatReviews(pool *pgxpool.Pool, q *db.Queries, files chatfiles.Store) *ChatReviews {
	return &ChatReviews{pool: pool, q: q, files: files}
}

// Channels lists the channels that can be reviewed: not those of private
// projects.
func (s *ChatReviews) Channels(ctx context.Context, org int64, search string, limit, offset int32) ([]model.ChatReviewChannel, int64, error) {
	rows, err := s.q.ListWorkChatReviewChannels(ctx, db.ListWorkChatReviewChannelsParams{OrganizationID: org, Q: search, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkChatReviewChannels(ctx, db.CountWorkChatReviewChannelsParams{OrganizationID: org, Q: search})
	out := make([]model.ChatReviewChannel, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.ChatReviewChannel{UUID: r.Uuid, Title: r.Title, Scope: r.Scope})
	}
	return out, total, err
}

// Create asks for a review. It is refused when nobody could approve it.
func (s *ChatReviews) Create(ctx context.Context, org, user int64, in model.ChatReviewInput) (model.ChatReview, error) {
	var out model.ChatReview
	reason, err := reasonText(in.Reason, minRequestReason)
	if err != nil {
		return out, err
	}
	hours := chatReviewHours
	if in.DurationHours != nil {
		if hours = *in.DurationHours; hours < 1 || hours > maxChatReviewHours {
			return out, invalid("duration_hours", "invalid", "must be between 1 and 72")
		}
	}
	now, err := s.q.WorkNow(ctx)
	if err != nil {
		return out, err
	}
	to := in.To
	if to.After(now.Time) {
		to = now.Time
	}
	switch {
	case in.From.IsZero():
		return out, invalid("from", "required", "from is required")
	case in.To.IsZero():
		return out, invalid("to", "required", "to is required")
	case !in.From.Before(to):
		return out, invalid("from", "invalid", "must be before to and in the past")
	case to.Sub(in.From) > maxChatReviewRange:
		return out, invalid("from", "too_long", "the range is at most 90 days")
	}
	reviewers, err := s.q.WorkChatReviewerIDs(ctx, org)
	if err != nil {
		return out, err
	}
	if !slices.ContainsFunc(reviewers, func(id int64) bool { return id != user }) {
		return out, model.ErrChatReviewNoApprover
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.CreateWorkChatReview(ctx, db.CreateWorkChatReviewParams{
			OrganizationID: org, ChannelUuid: in.ChannelUUID, RequestedBy: user, Reason: reason,
			RangeFrom: pgtype.Timestamptz{Time: in.From, Valid: true}, RangeTo: pgtype.Timestamptz{Time: to, Valid: true},
			DurationHours: int32(hours), // #nosec G115 -- at most 72
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrChannelNotFound
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "uq_work_chat_reviews_pending" {
			return model.ErrChatReviewPending
		}
		if err != nil {
			return err
		}
		out, err = changedChatReview(ctx, q, user, "created", row)
		return err
	})
	return out, err
}

// List returns the caller's own reviews or those of everybody else, newest
// first.
func (s *ChatReviews) List(ctx context.Context, org, user int64, f model.ChatReviewFilter) ([]model.ChatReview, int64, error) {
	status := pgtype.Text{String: f.Status, Valid: f.Status != ""}
	rows, err := s.q.ListWorkChatReviews(ctx, db.ListWorkChatReviewsParams{
		OrganizationID: org, UserID: user, Others: f.ToDecide, Status: status, LimitCount: f.Limit, OffsetCount: f.Offset,
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkChatReviews(ctx, db.CountWorkChatReviewsParams{OrganizationID: org, UserID: user, Others: f.ToDecide, Status: status})
	out := make([]model.ChatReview, 0, len(rows))
	for _, r := range rows {
		out = append(out, chatReview(r))
	}
	return out, total, err
}

// Get returns one review.
func (s *ChatReviews) Get(ctx context.Context, org int64, id uuid.UUID) (model.ChatReview, error) {
	r, err := getChatReview(ctx, s.q, org, id)
	return chatReview(r), err
}

func getChatReview(ctx context.Context, q *db.Queries, org int64, id uuid.UUID) (db.ListWorkChatReviewsRow, error) {
	rows, err := q.ListWorkChatReviews(ctx, db.ListWorkChatReviewsParams{OrganizationID: org, Uuid: pgtype.UUID{Bytes: id, Valid: true}, LimitCount: 1})
	if err != nil {
		return db.ListWorkChatReviewsRow{}, err
	}
	if len(rows) == 0 {
		return db.ListWorkChatReviewsRow{}, model.ErrChatReviewNotFound
	}
	return rows[0], nil
}

// Approve opens the channel to the person who asked, from now on. Nobody
// approves their own request; the database refuses it too.
func (s *ChatReviews) Approve(ctx context.Context, org, user int64, id uuid.UUID) (model.ChatReview, error) {
	return s.decide(ctx, org, user, id, model.RequestApproved, "")
}

// Reject refuses a request with a reason.
func (s *ChatReviews) Reject(ctx context.Context, org, user int64, id uuid.UUID, in model.ChatReviewRejection) (model.ChatReview, error) {
	reason, err := reasonText(in.Reason, 1)
	if err != nil {
		return model.ChatReview{}, err
	}
	return s.decide(ctx, org, user, id, model.RequestRejected, reason)
}

// Cancel takes the caller's own request back.
func (s *ChatReviews) Cancel(ctx context.Context, org, user int64, id uuid.UUID) (model.ChatReview, error) {
	return s.decide(ctx, org, user, id, model.RequestCancelled, "")
}

func (s *ChatReviews) decide(ctx context.Context, org, user int64, id uuid.UUID, status, reason string) (model.ChatReview, error) {
	var out model.ChatReview
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		r, err := getChatReview(ctx, q, org, id)
		if err != nil {
			return err
		}
		own := r.WorkChatReview.RequestedBy == user
		switch {
		case own != (status == model.RequestCancelled):
			return model.ErrChatReviewForbidden
		case r.Private && status == model.RequestApproved:
			return model.ErrChatReviewClosed
		}
		if status == model.RequestApproved {
			// Whoever asked may have left or lost the permission since.
			reviewers, err := q.WorkChatReviewerIDs(ctx, org)
			if err != nil {
				return err
			}
			if !slices.Contains(reviewers, r.WorkChatReview.RequestedBy) {
				return model.ErrChatReviewClosed
			}
		}
		row, err := q.DecideWorkChatReview(ctx, db.DecideWorkChatReviewParams{
			OrganizationID: org, ID: r.WorkChatReview.ID, Status: status, DecidedBy: user, DecisionReason: pgtype.Text{String: reason, Valid: reason != ""},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrChatReviewDecided
		}
		if err != nil {
			return err
		}
		out, err = changedChatReview(ctx, q, user, status, row)
		return err
	})
	return out, err
}

// Revoke ends an open review early.
func (s *ChatReviews) Revoke(ctx context.Context, org, user int64, id uuid.UUID) (model.ChatReview, error) {
	var out model.ChatReview
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := getChatReview(ctx, q, org, id); err != nil {
			return err
		}
		row, err := q.RevokeWorkChatReview(ctx, db.RevokeWorkChatReviewParams{OrganizationID: org, Uuid: id, RevokedBy: user})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrChatReviewClosed
		}
		if err != nil {
			return err
		}
		out, err = changedChatReview(ctx, q, user, "revoked", row)
		return err
	})
	return out, err
}

// changedChatReview writes the event and the audit entry of a change and
// returns the review after it.
func changedChatReview(ctx context.Context, q *db.Queries, user int64, action string, row db.WorkChatReview) (model.ChatReview, error) {
	r, err := getChatReview(ctx, q, row.OrganizationID, row.Uuid)
	if err != nil {
		return model.ChatReview{}, err
	}
	out := chatReview(r)
	event := map[string]string{
		"created": events.WorkChatReviewCreated, model.RequestApproved: events.WorkChatReviewApproved, model.RequestRejected: events.WorkChatReviewRejected,
		model.RequestCancelled: events.WorkChatReviewCancelled, "revoked": events.WorkChatReviewRevoked,
	}[action]
	ev, err := events.NewDomain(event, row.OrganizationID, events.WorkPayload{EntityUUID: row.Uuid})
	if err != nil {
		return out, err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_chat_review", &row.ID, &row.Uuid).WithActor(user)); err != nil {
		return out, err
	}
	return out, audit.Append(ctx, q, row.OrganizationID, ChatReviewAudit(user, action, row.Uuid, ChatReviewPayload(out)))
}

// ChatReviewPayload is what the audit logs say about a review. The reasons are
// never in it: the log cannot be cleaned.
func ChatReviewPayload(r model.ChatReview) map[string]any {
	p := map[string]any{"channel_uuid": r.ChannelUUID.String(), "from": r.From, "to": r.To, "duration_hours": r.DurationHours}
	if r.ExpiresAt != nil {
		p["expires_at"] = *r.ExpiresAt
	}
	return p
}

// ChatReviewAudit is an audit entry of a review.
func ChatReviewAudit(user int64, action string, id uuid.UUID, payload map[string]any) audit.Entry {
	return audit.Entry{Actor: audit.User(user), Action: model.ChatReviewResource + "." + action, Resource: model.ChatReviewResource, ResourceUUID: id, Payload: payload}
}

// open returns the review when the caller may read with it at this moment.
func (s *ChatReviews) open(ctx context.Context, q *db.Queries, org, user int64, id uuid.UUID) (db.LockWorkChatReviewForReadingRow, error) {
	r, err := q.LockWorkChatReviewForReading(ctx, db.LockWorkChatReviewForReadingParams{OrganizationID: org, Uuid: id, UserID: user})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return r, model.ErrChatReviewNotFound
	case err != nil:
		return r, err
	case !r.Open || r.Private:
		return r, model.ErrChatReviewClosed
	}
	return r, nil
}

// Messages returns messages of the range, oldest first, and records which
// ones. When that fails, nothing is returned.
func (s *ChatReviews) Messages(ctx context.Context, org, user int64, id uuid.UUID, limit, offset int32) ([]model.ChatReviewMessage, int64, audit.Entry, error) {
	var out []model.ChatReviewMessage
	var total int64
	var entry audit.Entry
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		r, err := s.open(ctx, q, org, user, id)
		if err != nil {
			return err
		}
		rows, err := q.ListWorkChatReviewMessages(ctx, db.ListWorkChatReviewMessagesParams{
			OrganizationID: org, ThreadID: r.ThreadID, RangeFrom: r.RangeFrom, RangeTo: r.RangeTo, LimitCount: limit, OffsetCount: offset,
		})
		if err != nil {
			return err
		}
		if total, err = q.CountWorkChatReviewMessages(ctx, db.CountWorkChatReviewMessagesParams{
			OrganizationID: org, ThreadID: r.ThreadID, RangeFrom: r.RangeFrom, RangeTo: r.RangeTo,
		}); err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(rows))
		for i, m := range rows {
			ids[i] = m.Uuid
		}
		files, err := chatfiles.List(ctx, q, org, ids)
		if err != nil {
			return err
		}
		out = make([]model.ChatReviewMessage, 0, len(rows))
		for _, m := range rows {
			msg := model.ChatReviewMessage{
				UUID: m.Uuid, ParentUUID: uuidPtr(m.ParentUuid), Sender: model.UserRef{UUID: m.SenderUuid, Name: m.SenderName, Surname: m.SenderSurname},
				Body: m.Body, IsAI: m.IsAi, CreatedAt: m.CreatedAt.Time.UTC(), EditedAt: timePtr(m.EditedAt), DeletedAt: timePtr(m.DeletedAt), Files: files[m.Uuid],
			}
			if msg.Files == nil {
				msg.Files = []chatfiles.File{}
			}
			out = append(out, msg)
		}
		payload := map[string]any{"channel_uuid": r.ChannelUuid.String(), "limit": limit, "offset": offset, "count": len(rows)}
		if len(ids) > 0 {
			payload["first_message_uuid"], payload["last_message_uuid"] = ids[0].String(), ids[len(ids)-1].String()
		}
		entry = ChatReviewAudit(user, "read", id, payload)
		return audit.Append(ctx, q, org, entry)
	})
	if err != nil {
		return nil, 0, audit.Entry{}, err
	}
	return out, total, entry, nil
}

// FileURL returns a short-lived link to a file of a message in the range, and
// records that. The link is made first, so only files that exist are recorded.
func (s *ChatReviews) FileURL(ctx context.Context, org, user int64, id, message, file uuid.UUID) (attachmentsmodel.SignedURL, audit.Entry, error) {
	allowed := func(q *db.Queries) (db.LockWorkChatReviewForReadingRow, error) {
		r, err := s.open(ctx, q, org, user, id)
		if err != nil {
			return r, err
		}
		found, err := q.WorkChatReviewHasMessage(ctx, db.WorkChatReviewHasMessageParams{
			OrganizationID: org, ThreadID: r.ThreadID, Uuid: message, RangeFrom: r.RangeFrom, RangeTo: r.RangeTo,
		})
		if err == nil && !found {
			err = model.ErrMessageNotFound
		}
		return r, err
	}
	if _, err := allowed(s.q); err != nil {
		return attachmentsmodel.SignedURL{}, audit.Entry{}, err
	}
	link, err := chatfiles.URL(ctx, s.q, s.files, org, message, file)
	if err != nil {
		return attachmentsmodel.SignedURL{}, audit.Entry{}, err
	}
	var entry audit.Entry
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		r, err := allowed(q)
		if err != nil {
			return err
		}
		entry = ChatReviewAudit(user, "file_opened", id, map[string]any{
			"channel_uuid": r.ChannelUuid.String(), "message_uuid": message.String(), "attachment_uuid": file.String(),
		})
		return audit.Append(ctx, q, org, entry)
	})
	if err != nil {
		return attachmentsmodel.SignedURL{}, audit.Entry{}, err
	}
	return link, entry, nil
}

func chatReview(r db.ListWorkChatReviewsRow) model.ChatReview {
	v := r.WorkChatReview
	out := model.ChatReview{
		UUID: v.Uuid, ChannelUUID: r.ChannelUuid, User: model.UserRef{UUID: r.UserUuid, Name: r.UserName, Surname: r.UserSurname},
		From: v.RangeFrom.Time.UTC(), To: v.RangeTo.Time.UTC(), DurationHours: v.DurationHours, Reason: v.Reason, Status: v.Status, Open: r.Open && !r.Private,
		CreatedAt: v.CreatedAt.Time.UTC(), DecidedAt: timePtr(v.DecidedAt), DecisionReason: textPtr(v.DecisionReason),
		ExpiresAt: timePtr(v.ExpiresAt), RevokedAt: timePtr(v.RevokedAt),
	}
	if !r.Private {
		out.Channel = &model.ChatReviewChannel{UUID: r.ChannelUuid, Title: r.ChannelTitle, Scope: r.ChannelScope}
	}
	if r.DeciderUuid.Valid {
		out.DecidedBy = &model.UserRef{UUID: r.DeciderUuid.Bytes, Name: r.DeciderName, Surname: r.DeciderSurname}
	}
	return out
}
