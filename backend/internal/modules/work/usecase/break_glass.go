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
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits of break-glass access; the database checks the maximum and the reason
// too.
const (
	breakGlassMinutes    = 60
	minBreakGlassMinutes = 15
	maxBreakGlassMinutes = 240
	minBreakGlassReason  = 10
	maxBreakGlassReason  = 500
)

// BreakGlass lets somebody make themselves a manager of the organization for a
// short time (TMS-13). The access itself is read from the open row by the
// authz queries; private projects stay closed.
type BreakGlass struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// NewBreakGlass builds the use case.
func NewBreakGlass(pool *pgxpool.Pool, q *db.Queries) *BreakGlass {
	return &BreakGlass{pool: pool, q: q}
}

// Start opens access for the caller. The routes ask for the permission and the
// step-up. The reason stays in the table: the audit log cannot be cleaned.
func (s *BreakGlass) Start(ctx context.Context, scope orgctx.Scope, user int64, in model.BreakGlassInput) (model.BreakGlass, error) {
	reason := strings.TrimSpace(in.Reason)
	if n := utf8.RuneCountInString(reason); n < minBreakGlassReason {
		return model.BreakGlass{}, invalid("reason", "too_short", "at least 10 characters")
	} else if n > maxBreakGlassReason {
		return model.BreakGlass{}, invalid("reason", "too_long", "at most 500 characters")
	}
	minutes := int32(breakGlassMinutes)
	if in.DurationMinutes != nil {
		if *in.DurationMinutes < minBreakGlassMinutes || *in.DurationMinutes > maxBreakGlassMinutes {
			return model.BreakGlass{}, invalid("duration_minutes", "invalid", "must be between 15 and 240")
		}
		minutes = int32(*in.DurationMinutes) // #nosec G115 -- at most 240
	}
	var row db.WorkBreakGlass
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.WorkLockMemberForBreakGlass(ctx, db.WorkLockMemberForBreakGlassParams{OrganizationID: scope.ID, UserID: user}); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrBreakGlassForbidden
		} else if err != nil {
			return err
		}
		open, err := q.WorkBreakGlassOpen(ctx, db.WorkBreakGlassOpenParams{OrganizationID: scope.ID, UserID: user})
		if err != nil {
			return err
		}
		if open {
			return model.ErrBreakGlassActive
		}
		if row, err = q.StartWorkBreakGlass(ctx, db.StartWorkBreakGlassParams{OrganizationID: scope.ID, UserID: user, Reason: reason, Minutes: minutes}); err != nil {
			return err
		}
		return recordBreakGlass(ctx, q, events.WorkBreakGlassStarted, row, user, StartedBreakGlass(row.ExpiresAt.Time))
	})
	if err != nil {
		return model.BreakGlass{}, err
	}
	return s.get(ctx, scope.ID, pgtype.Int8{Int64: user, Valid: true}, row.Uuid)
}

// Revoke ends access early: the person's own, or anybody's with
// tenant.work.admin. It reports false when it had already ended.
func (s *BreakGlass) Revoke(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID) (model.BreakGlass, bool, error) {
	only := visibleTo(scope, user)
	changed := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.RevokeWorkBreakGlass(ctx, db.RevokeWorkBreakGlassParams{OrganizationID: scope.ID, Uuid: id, UserID: only, RevokedBy: user})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		changed = true
		return recordBreakGlass(ctx, q, events.WorkBreakGlassRevoked, row, user, nil)
	})
	if err != nil {
		return model.BreakGlass{}, false, err
	}
	out, err := s.get(ctx, scope.ID, only, id)
	return out, changed, err
}

// List returns the history, newest first: everything with tenant.work.admin,
// else the caller's own.
func (s *BreakGlass) List(ctx context.Context, scope orgctx.Scope, user int64, limit, offset int32) ([]model.BreakGlass, int64, error) {
	only := visibleTo(scope, user)
	rows, err := s.q.ListWorkBreakGlass(ctx, db.ListWorkBreakGlassParams{OrganizationID: scope.ID, UserID: only, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkBreakGlass(ctx, db.CountWorkBreakGlassParams{OrganizationID: scope.ID, UserID: only})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.BreakGlass, 0, len(rows))
	for _, r := range rows {
		out = append(out, breakGlass(r))
	}
	return out, total, nil
}

func (s *BreakGlass) get(ctx context.Context, org int64, only pgtype.Int8, id uuid.UUID) (model.BreakGlass, error) {
	rows, err := s.q.ListWorkBreakGlass(ctx, db.ListWorkBreakGlassParams{OrganizationID: org, UserID: only, Uuid: pgtype.UUID{Bytes: id, Valid: true}, LimitCount: 1})
	if err != nil {
		return model.BreakGlass{}, err
	}
	if len(rows) == 0 {
		return model.BreakGlass{}, model.ErrBreakGlassNotFound
	}
	return breakGlass(rows[0]), nil
}

// visibleTo is the user filter of the caller; NULL is everybody.
func visibleTo(scope orgctx.Scope, user int64) pgtype.Int8 {
	return pgtype.Int8{Int64: user, Valid: !scope.Has(rbac.PermTenantWorkAdmin)}
}

// StartedBreakGlass is the audit payload of opened access.
func StartedBreakGlass(expires time.Time) map[string]any {
	return map[string]any{"expires_at": expires.UTC()}
}

// recordBreakGlass writes the event and the audit entry of a change.
func recordBreakGlass(ctx context.Context, q *db.Queries, event string, row db.WorkBreakGlass, user int64, payload map[string]any) error {
	ev, err := events.NewDomain(event, row.OrganizationID, events.WorkPayload{EntityUUID: row.Uuid})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_break_glass", &row.ID, &row.Uuid).WithActor(user)); err != nil {
		return err
	}
	return audit.Append(ctx, q, row.OrganizationID, audit.Entry{
		Actor: audit.User(user), Action: event, Resource: model.BreakGlassResource, ResourceUUID: row.Uuid, Payload: payload,
	})
}

func breakGlass(r db.ListWorkBreakGlassRow) model.BreakGlass {
	out := model.BreakGlass{
		UUID: r.Uuid, User: model.BreakGlassPerson{UUID: r.UserUuid, Name: r.UserName, Surname: r.UserSurname},
		Reason: r.Reason, Status: r.Status, StartsAt: r.StartsAt.Time.UTC(), ExpiresAt: r.ExpiresAt.Time.UTC(), RevokedAt: timePtr(r.RevokedAt),
	}
	if r.RevokerUuid.Valid {
		out.RevokedBy = &model.BreakGlassPerson{UUID: r.RevokerUuid.Bytes, Name: r.RevokerName, Surname: r.RevokerSurname}
	}
	return out
}
