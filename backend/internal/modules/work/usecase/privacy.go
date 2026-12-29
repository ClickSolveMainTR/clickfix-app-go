package usecase

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	privacyTitleMax = 200
	privacyBodyMax  = 50_000
)

// Privacy publishes the privacy notices of an organization and records who
// read them (TMS-82). Reading is not consent.
type Privacy struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// NewPrivacy builds the use case.
func NewPrivacy(pool *pgxpool.Pool, q *db.Queries) *Privacy { return &Privacy{pool: pool, q: q} }

// PrivacyReader is the person a notice is shown to: a user of the panel or a
// customer of the portal.
type PrivacyReader struct {
	audience      string
	user, contact pgtype.Int8
	actor         audit.Actor
}

// EmployeeReader is a user of the panel.
func EmployeeReader(user int64) PrivacyReader {
	return PrivacyReader{audience: model.PrivacyEmployee, user: pgtype.Int8{Int64: user, Valid: true}, actor: audit.User(user)}
}

// CustomerReader is a customer signed in to the portal.
func CustomerReader(me model.PortalMe) PrivacyReader {
	return PrivacyReader{audience: model.PrivacyCustomer, contact: pgtype.Int8{Int64: me.ContactID, Valid: true}, actor: audit.Customer(me.AccountID)}
}

func validAudience(audience string) error {
	if audience != model.PrivacyEmployee && audience != model.PrivacyCustomer {
		return invalid("audience", "invalid", "audience must be employee or customer")
	}
	return nil
}

// List returns the versions of an audience, newest first.
func (s *Privacy) List(ctx context.Context, org int64, audience string, limit, offset int32) ([]model.PrivacyNoticeStats, int64, error) {
	if err := validAudience(audience); err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListWorkPrivacyNotices(ctx, db.ListWorkPrivacyNoticesParams{OrganizationID: org, Audience: audience, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkPrivacyNotices(ctx, db.CountWorkPrivacyNoticesParams{OrganizationID: org, Audience: audience})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.PrivacyNoticeStats, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.PrivacyNoticeStats{
			PrivacyNotice: model.PrivacyNotice{UUID: r.Uuid, Audience: r.Audience, Version: r.Version, Title: r.Title, Body: r.Body, PublishedAt: r.PublishedAt.Time.UTC()},
			ReadCount:     r.ReadCount, UnreadCount: int64(r.UnreadCount),
		})
	}
	return out, total, nil
}

// Publish adds a version, which everybody it is for has to read again.
func (s *Privacy) Publish(ctx context.Context, org, user int64, in model.PrivacyNoticeInput) (model.PrivacyNotice, error) {
	if err := validAudience(in.Audience); err != nil {
		return model.PrivacyNotice{}, err
	}
	title, body := strings.TrimSpace(in.Title), strings.TrimSpace(in.Body)
	if n := utf8.RuneCountInString(title); n == 0 || n > privacyTitleMax {
		return model.PrivacyNotice{}, invalid("title", "invalid", "title must be 1 to 200 characters")
	}
	if n := utf8.RuneCountInString(body); n == 0 || n > privacyBodyMax {
		return model.PrivacyNotice{}, invalid("body", "invalid", "body must be 1 to 50000 characters")
	}
	var row db.WorkPrivacyNotice
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockWorkConfig(ctx, org); err != nil {
			return err
		}
		var err error
		if row, err = q.CreateWorkPrivacyNotice(ctx, db.CreateWorkPrivacyNoticeParams{
			OrganizationID: org, Audience: in.Audience, Title: title, Body: body, PublishedBy: pgtype.Int8{Int64: user, Valid: true},
		}); err != nil {
			return err
		}
		return privacyRecord(ctx, q, org, events.WorkPrivacyNoticePublished, "published", audit.User(user), user, row)
	})
	return privacyNotice(row), err
}

// People lists who has read a version, or who still has to. Customers need
// tenant.contacts.read as well: the list names contacts.
func (s *Privacy) People(ctx context.Context, org orgctx.Scope, id uuid.UUID, read bool, limit, offset int32) ([]model.PrivacyPerson, int64, error) {
	n, err := s.notice(ctx, s.q, org.ID, id)
	if err != nil {
		return nil, 0, err
	}
	if n.Audience == model.PrivacyCustomer && !org.Has(rbac.PermTenantContactsRead) {
		return nil, 0, model.ErrForbidden
	}
	rows, err := s.q.ListWorkPrivacyPeople(ctx, db.ListWorkPrivacyPeopleParams{OrganizationID: org.ID, NoticeID: n.ID, HasRead: read, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkPrivacyPeople(ctx, db.CountWorkPrivacyPeopleParams{OrganizationID: org.ID, NoticeID: n.ID, HasRead: read})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.PrivacyPerson, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.PrivacyPerson{UUID: r.PersonUuid, Name: r.PersonName, Email: r.PersonEmail, ReadAt: privacyTime(r.ReadAt)})
	}
	return out, total, nil
}

// Current returns the notice the reader is shown.
func (s *Privacy) Current(ctx context.Context, org orgctx.Scope, reader PrivacyReader) (model.OwnPrivacyNotice, error) {
	row, err := s.q.CurrentWorkPrivacyNotice(ctx, db.CurrentWorkPrivacyNoticeParams{OrganizationID: org.ID, Audience: reader.audience})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.OwnPrivacyNotice{}, nil
	}
	if err != nil {
		return model.OwnPrivacyNotice{}, err
	}
	return s.own(ctx, org, reader, row)
}

// Read records that the reader has read the current version. Only the first
// time counts; the bool tells whether this was it.
func (s *Privacy) Read(ctx context.Context, org orgctx.Scope, reader PrivacyReader, id uuid.UUID) (model.OwnPrivacyNotice, bool, error) {
	if onBehalf(ctx, org) {
		return model.OwnPrivacyNotice{}, false, model.ErrPrivacyOnBehalf
	}
	var row db.WorkPrivacyNotice
	first := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if row, err = s.notice(ctx, q, org.ID, id); err != nil {
			return err
		}
		if row.Audience != reader.audience {
			return model.ErrPrivacyNoticeNotFound
		}
		current, err := q.CurrentWorkPrivacyNotice(ctx, db.CurrentWorkPrivacyNoticeParams{OrganizationID: org.ID, Audience: reader.audience})
		if err != nil {
			return err
		}
		if current.ID != row.ID {
			return model.ErrPrivacyNoticeSuperseded
		}
		n, err := q.CreateWorkPrivacyRead(ctx, db.CreateWorkPrivacyReadParams{OrganizationID: org.ID, NoticeID: row.ID, UserID: reader.user, ContactID: reader.contact})
		if err != nil || n == 0 {
			return err
		}
		first = true
		return privacyRecord(ctx, q, org.ID, events.WorkPrivacyNoticeRead, "read", reader.actor, reader.user.Int64, row)
	})
	if err != nil {
		return model.OwnPrivacyNotice{}, false, err
	}
	out, err := s.own(ctx, org, reader, row)
	return out, first, err
}

func (s *Privacy) own(ctx context.Context, org orgctx.Scope, reader PrivacyReader, row db.WorkPrivacyNotice) (model.OwnPrivacyNotice, error) {
	at, err := s.q.WorkPrivacyReadAt(ctx, db.WorkPrivacyReadAtParams{OrganizationID: org.ID, NoticeID: row.ID, UserID: reader.user, ContactID: reader.contact})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return model.OwnPrivacyNotice{}, err
	}
	n := privacyNotice(row)
	return model.OwnPrivacyNotice{Notice: &n, ReadAt: privacyTime(at), MustRead: !at.Valid && !onBehalf(ctx, org)}, nil
}

func (s *Privacy) notice(ctx context.Context, q *db.Queries, org int64, id uuid.UUID) (db.WorkPrivacyNotice, error) {
	row, err := q.GetWorkPrivacyNotice(ctx, db.GetWorkPrivacyNoticeParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrPrivacyNoticeNotFound
	}
	return row, err
}

// onBehalf tells whether somebody else acts in the session: platform support
// or an impersonator.
func onBehalf(ctx context.Context, org orgctx.Scope) bool {
	p, _ := authctx.PrincipalFrom(ctx)
	return org.Support || p.ImpersonatorUserID != nil
}

// privacyRecord writes the event and the audit entry. user is 0 for customers.
func privacyRecord(ctx context.Context, q *db.Queries, org int64, event, action string, actor audit.Actor, user int64, row db.WorkPrivacyNotice) error {
	ev, err := events.NewDomain(event, org, events.WorkPayload{EntityUUID: row.Uuid})
	if err != nil {
		return err
	}
	if user > 0 {
		ev = ev.WithActor(user)
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("privacy_notice", &row.ID, &row.Uuid)); err != nil {
		return err
	}
	return audit.Append(ctx, q, org, audit.Entry{
		Actor: actor, Action: model.PrivacyResource + "." + action, Resource: model.PrivacyResource, ResourceUUID: row.Uuid,
		Payload: map[string]any{"audience": row.Audience, "version": row.Version},
	})
}

func privacyNotice(r db.WorkPrivacyNotice) model.PrivacyNotice {
	return model.PrivacyNotice{UUID: r.Uuid, Audience: r.Audience, Version: r.Version, Title: r.Title, Body: r.Body, PublishedAt: r.PublishedAt.Time.UTC()}
}

func privacyTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	at := t.Time.UTC()
	return &at
}
