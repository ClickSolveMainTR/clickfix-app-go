package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxMonitorMessage = 500

// Uptime receives what Uptime Kuma reports about the monitors of a project
// (TMS-58).
type Uptime struct {
	projects *Projects
	module   *Service
}

// NewUptime builds the use case.
func NewUptime(projects *Projects, module *Service) *Uptime {
	return &Uptime{projects: projects, module: module}
}

func toUptimeWebhook(r db.WorkUptimeWebhook) model.UptimeWebhook {
	return model.UptimeWebhook{UUID: r.Uuid, LastDeliveryAt: timePtr(r.LastDeliveryAt), CreatedAt: r.CreatedAt.Time}
}

// Webhook returns the webhook of a project, nil when there is none.
func (s *Uptime) Webhook(ctx context.Context, org, user int64, project uuid.UUID) (*model.UptimeWebhook, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return nil, err
	}
	row, err := s.projects.q.GetWorkUptimeWebhook(ctx, db.GetWorkUptimeWebhookParams{OrganizationID: org, ProjectID: p.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := toUptimeWebhook(row)
	return &out, nil
}

// CreateWebhook makes the webhook of a project, or replaces it: the address and
// the secret of an older one stop working.
func (s *Uptime) CreateWebhook(ctx context.Context, org, user int64, project uuid.UUID) (model.NewUptimeWebhook, error) {
	var out model.NewUptimeWebhook
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return out, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return out, fmt.Errorf("webhook secret: %w", err)
	}
	secret := hex.EncodeToString(raw)
	hash := sha256.Sum256([]byte(secret))
	var row db.WorkUptimeWebhook
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "uptime_webhook_created", p.Uuid, map[string]any{"webhook_uuid": row.Uuid.String()})}
	}
	err = s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		row, err = q.PutWorkUptimeWebhook(ctx, db.PutWorkUptimeWebhookParams{OrganizationID: org, ProjectID: p.ID, SecretHash: hash[:]})
		if err != nil {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{"monitors"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID})
	})
	if err != nil {
		return out, err
	}
	return model.NewUptimeWebhook{UptimeWebhook: toUptimeWebhook(row), Secret: secret}, nil
}

// DeleteWebhook removes the webhook of a project.
func (s *Uptime) DeleteWebhook(ctx context.Context, org, user int64, project uuid.UUID) error {
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return err
	}
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "uptime_webhook_deleted", p.Uuid, map[string]any{})}
	}
	return s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		n, err := q.DeleteWorkUptimeWebhook(ctx, db.DeleteWorkUptimeWebhookParams{OrganizationID: org, ProjectID: p.ID})
		if err == nil && n == 0 {
			err = model.ErrMonitorNotFound
		}
		if err != nil {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{"monitors"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID})
	})
}

// Events are the latest changes of the monitors of a project.
func (s *Uptime) Events(ctx context.Context, org, user int64, project uuid.UUID) ([]model.MonitorEvent, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return nil, err
	}
	rows, err := s.projects.q.ListWorkMonitorEvents(ctx, db.ListWorkMonitorEventsParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]model.MonitorEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.MonitorEvent{
			UUID: r.Uuid, Monitor: r.MonitorUuid, Environment: r.EnvironmentUuid, Name: r.ExternalName,
			Up: r.Up, Message: r.Message, OccurredAt: r.OccurredAt.Time,
		})
	}
	return out, nil
}

// kumaDelivery is the body of the webhook notification of Uptime Kuma. A test
// notification carries neither heartbeat nor monitor.
type kumaDelivery struct {
	Heartbeat *struct {
		Status int    `json:"status"`
		Time   string `json:"time"`
		Msg    string `json:"msg"`
	} `json:"heartbeat"`
	Monitor *struct {
		Name string `json:"name"`
	} `json:"monitor"`
}

// Uptime Kuma writes heartbeat times in UTC without a zone.
const kumaTime = "2006-01-02 15:04:05"

// kumaState reads a delivery. ok is false when it says nothing about up or
// down: a test, or a pending (2) or maintenance (3) heartbeat.
func kumaState(body []byte, now time.Time) (name string, up bool, message string, at time.Time, ok bool, err error) {
	var in kumaDelivery
	if err = json.Unmarshal(body, &in); err != nil {
		return name, up, message, at, false, invalid("body", "invalid", "the body must be the JSON of a webhook notification")
	}
	if in.Heartbeat == nil || in.Monitor == nil || in.Monitor.Name == "" || (in.Heartbeat.Status != 0 && in.Heartbeat.Status != 1) {
		return name, up, message, at, false, nil
	}
	at, perr := time.Parse(kumaTime, in.Heartbeat.Time)
	if perr != nil || at.After(now.Add(5*time.Minute)) {
		at = now
	}
	message = strings.ToValidUTF8(in.Heartbeat.Msg, "")
	if utf8.RuneCountInString(message) > maxMonitorMessage {
		message = string([]rune(message)[:maxMonitorMessage])
	}
	return strings.TrimSpace(in.Monitor.Name), in.Heartbeat.Status == 1, message, at, true, nil
}

// Receive takes a delivery of the webhook of a project. A monitor that no
// environment has is accepted and ignored.
func (s *Uptime) Receive(ctx context.Context, hook uuid.UUID, secret string, body []byte) error {
	row, err := s.projects.q.GetWorkUptimeWebhookForDelivery(ctx, hook)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrUptimeSignature
	}
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(secret))
	if subtle.ConstantTimeCompare(hash[:], row.SecretHash) != 1 {
		return model.ErrUptimeSignature
	}
	org := row.OrganizationID
	if err := s.module.Gate(ctx, org); err != nil {
		return err
	}
	name, up, message, at, ok, err := kumaState(body, time.Now())
	if err != nil {
		return err
	}
	if ok {
		if err := s.apply(ctx, row, name, up, message, at); err != nil && !errors.Is(err, model.ErrArchived) {
			return err
		}
	}
	return s.projects.q.TouchWorkUptimeDelivery(ctx, db.TouchWorkUptimeDeliveryParams{OrganizationID: org, ID: row.ID})
}

func (s *Uptime) apply(ctx context.Context, hook db.WorkUptimeWebhook, name string, up bool, message string, at time.Time) error {
	org := hook.OrganizationID
	stamp := pgtype.Timestamptz{Time: at, Valid: true}
	return s.projects.withTx(ctx, func(q *db.Queries) error {
		// The lock keeps two deliveries of a project in order.
		p, err := lockOpen(ctx, q, org, hook.ProjectID)
		if err != nil {
			return err
		}
		m, err := q.GetWorkKumaMonitor(ctx, db.GetWorkKumaMonitorParams{OrganizationID: org, ProjectID: p.ID, Name: name})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if m.LastCheckedAt.Valid && at.Before(m.LastCheckedAt.Time) {
			return nil // older than what is known
		}
		if err := q.SetWorkMonitorState(ctx, db.SetWorkMonitorStateParams{OrganizationID: org, ID: m.ID, Up: pgtype.Bool{Bool: up, Valid: true}, CheckedAt: stamp}); err != nil {
			return err
		}
		if m.LastUp.Valid && m.LastUp.Bool == up {
			return nil
		}
		if err := q.CreateWorkMonitorEvent(ctx, db.CreateWorkMonitorEventParams{OrganizationID: org, MonitorID: m.ID, Up: up, Message: message, OccurredAt: stamp}); err != nil {
			return err
		}
		if err := q.PruneWorkMonitorEvents(ctx, db.PruneWorkMonitorEventsParams{OrganizationID: org, MonitorID: m.ID}); err != nil {
			return err
		}
		// A monitor that is up the first time was never down: history only.
		if !m.LastUp.Valid && up {
			return nil
		}
		event, action := events.WorkMonitorDown, "monitor_down"
		if up {
			event, action = events.WorkMonitorUp, "monitor_up"
		}
		ev, err := events.NewDomain(event, org, events.WorkPayload{EntityUUID: m.Uuid})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_monitor", &m.ID, &m.Uuid)); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, audit.Entry{
			Actor: audit.System(), Action: model.Resource + "." + action, Resource: model.Resource, ResourceUUID: p.Uuid,
			Payload: map[string]any{"monitor_link_uuid": m.Uuid.String()},
		})
	})
}
