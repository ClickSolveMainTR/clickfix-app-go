package oncall

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/supportops"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	KindHTTP      = "http"
	KindHeartbeat = "heartbeat"
	// HeartbeatSecretHeader carries the secret of a heartbeat monitor.
	HeartbeatSecretHeader = "X-Webhook-Secret"
	// heartbeatGrace absorbs the jitter of the sender's scheduler.
	heartbeatGrace = time.Minute
)

func newHeartbeatSecret() (string, []byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	secret := hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(secret))
	return secret, sum[:], nil
}

// heartbeatState tells whether a heartbeat monitor is up. known is false while
// no ping has arrived and the first one is not late yet.
func heartbeatState(m db.UptimeMonitor, now time.Time) (up, known bool) {
	last := m.HeartbeatSince.Time
	if m.LastPingAt.Valid {
		last = m.LastPingAt.Time
	}
	up = now.Sub(last) <= time.Duration(m.IntervalSeconds)*time.Second+heartbeatGrace
	return up, m.LastPingAt.Valid || !up
}

// Ping records a heartbeat. An unknown monitor and a wrong secret look alike.
func (s *Service) Ping(ctx context.Context, id uuid.UUID, secret string) error {
	m, err := s.Repo.Q.OncallHeartbeatMonitor(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return supportops.ErrDenied
	}
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(secret))
	if subtle.ConstantTimeCompare(sum[:], m.HeartbeatSecretHash) != 1 {
		return supportops.ErrDenied
	}
	return s.Repo.Q.OncallHeartbeatPing(ctx, db.OncallHeartbeatPingParams{OrganizationID: m.OrganizationID, ID: m.ID})
}

// ReplaceHeartbeatSecret gives a heartbeat monitor a new secret.
func (s *Service) ReplaceHeartbeatSecret(ctx context.Context, org int64, id uuid.UUID) (string, error) {
	secret, hash, err := newHeartbeatSecret()
	if err != nil {
		return "", err
	}
	n, err := s.Repo.Q.OncallSetHeartbeatSecret(ctx, db.OncallSetHeartbeatSecretParams{OrganizationID: org, Uuid: id, HeartbeatSecretHash: hash})
	if err == nil && n == 0 {
		err = supportops.ErrInvalid
	}
	return secret, err
}

// receivePing serves POST /v1/webhooks/heartbeat/{uuid}; the secret is the permission.
func (s *Service) receivePing(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("uuid"))
	if err != nil {
		err = supportops.ErrDenied
	} else {
		err = s.Ping(r.Context(), id, r.Header.Get(HeartbeatSecretHeader))
	}
	switch {
	case errors.Is(err, supportops.ErrDenied):
		response.Unauthorized(w, r, "Unknown heartbeat monitor or secret")
	case err != nil:
		supportops.Fail(w, r, err)
	default:
		response.JSON(w, r, http.StatusOK, map[string]bool{"accepted": true})
	}
}
