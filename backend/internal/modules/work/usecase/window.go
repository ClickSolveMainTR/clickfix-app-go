package usecase

import (
	"context"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/jackc/pgx/v5/pgtype"
)

// Length of temporary access (TMS-12); the database checks the maximum too.
const (
	defaultAccess = 7 * 24 * time.Hour
	maxAccess     = 30 * 24 * time.Hour
)

// accessWindow turns the request into a window on the database clock; nil is
// permanent.
func accessWindow(ctx context.Context, q *db.Queries, in *model.Temporary) (authz.Window, error) {
	if in == nil {
		return authz.Window{}, nil
	}
	now, err := q.WorkNow(ctx)
	if err != nil {
		return authz.Window{}, err
	}
	return windowAt(now.Time, *in)
}

// windowAt fills in the defaults. A start in the past is now. PostgreSQL keeps
// microseconds, so the window does too.
func windowAt(now time.Time, in model.Temporary) (authz.Window, error) {
	w := authz.Window{StartsAt: now.UTC()}
	if in.StartsAt != nil && in.StartsAt.After(now) {
		w.StartsAt = in.StartsAt.UTC().Truncate(time.Microsecond)
	}
	w.ExpiresAt = w.StartsAt.Add(defaultAccess)
	if in.ExpiresAt != nil {
		w.ExpiresAt = in.ExpiresAt.UTC().Truncate(time.Microsecond)
	}
	if !w.ExpiresAt.After(w.StartsAt) {
		return authz.Window{}, invalid("temporary.expires_at", "invalid", "must be in the future and after starts_at")
	}
	if w.ExpiresAt.Sub(w.StartsAt) > maxAccess {
		return authz.Window{}, invalid("temporary.expires_at", "too_long", "at most 30 days after the start")
	}
	return w, nil
}

// timePtr is nil for permanent access.
func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	utc := t.Time.UTC()
	return &utc
}

// timestamps are the columns of a window; NULL for a permanent one.
func timestamps(w authz.Window) (starts, expires pgtype.Timestamptz) {
	return pgtype.Timestamptz{Time: w.StartsAt, Valid: !w.Permanent()}, pgtype.Timestamptz{Time: w.ExpiresAt, Valid: !w.Permanent()}
}

// WithWindow adds the start and end of temporary access to an audit payload.
func WithWindow(payload map[string]any, window authz.Window) map[string]any {
	if !window.Permanent() {
		payload["starts_at"], payload["expires_at"] = window.StartsAt, window.ExpiresAt
	}
	return payload
}
