package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/eventdispatch"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// OutageConsumerName is the outbox consumer that opens requests for outages.
const OutageConsumerName = "work_outage_requests"

// OutageInbox is what the outage requests need of the inbox.
type OutageInbox interface {
	Create(ctx context.Context, org int64, actor convusecase.Actor, in convusecase.CreateInput) (db.Conversation, error)
	SystemNote(ctx context.Context, org, convID int64, content string, after func(ctx context.Context, tx *convrepository.Tx) error) error
}

// Outages opens a request when a monitor of a project goes down and notes on it
// when the monitor is up again (TMS-59).
type Outages struct {
	projects *Projects
	module   *Service
	inbox    OutageInbox
}

// NewOutages builds the use case. The inbox may come later (SetInbox).
func NewOutages(projects *Projects, module *Service) *Outages {
	return &Outages{projects: projects, module: module}
}

// SetInbox gives the inbox the requests are opened in.
func (s *Outages) SetInbox(inbox OutageInbox) { s.inbox = inbox }

// Setting returns the outage setting of a project, nil while it is off.
func (s *Outages) Setting(ctx context.Context, org, user int64, project uuid.UUID) (*model.OutageSetting, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return nil, err
	}
	r, err := s.projects.q.GetWorkOutageSetting(ctx, db.GetWorkOutageSettingParams{OrganizationID: org, ProjectID: p.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &model.OutageSetting{InboxUUID: r.InboxUuid, InboxName: r.InboxName, ContactUUID: r.ContactUuid, ContactName: r.ContactName}, nil
}

// Put turns outage requests on, with the inbox and contact they are opened for.
func (s *Outages) Put(ctx context.Context, org, user int64, project uuid.UUID, in model.OutageSettingInput) (*model.OutageSetting, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return nil, err
	}
	inbox, err := s.projects.q.GetChannelInstanceByUUID(ctx, db.GetChannelInstanceByUUIDParams{OrganizationID: org, Uuid: in.InboxUUID})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && inbox.Status != "active" {
		return nil, invalid("inbox_uuid", "not_found", "an active inbox is required")
	}
	if err != nil {
		return nil, err
	}
	contact, err := s.projects.q.GetContactByUUID(ctx, db.GetContactByUUIDParams{OrganizationID: org, Uuid: in.ContactUUID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, invalid("contact_uuid", "not_found", "contact not found")
	}
	if err != nil {
		return nil, err
	}
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "outage_requests_enabled", p.Uuid, map[string]any{"inbox_uuid": inbox.Uuid.String(), "contact_uuid": contact.Uuid.String()})}
	}
	err = s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		if err := q.PutWorkOutageSetting(ctx, db.PutWorkOutageSettingParams{OrganizationID: org, ProjectID: p.ID, InboxID: inbox.ID, ContactID: contact.ID}); err != nil {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{"monitors"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID})
	})
	if err != nil {
		return nil, err
	}
	return s.Setting(ctx, org, user, project)
}

// Delete turns outage requests off.
func (s *Outages) Delete(ctx context.Context, org, user int64, project uuid.UUID) error {
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return err
	}
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "outage_requests_disabled", p.Uuid, map[string]any{})}
	}
	return s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		n, err := q.DeleteWorkOutageSetting(ctx, db.DeleteWorkOutageSettingParams{OrganizationID: org, ProjectID: p.ID})
		if err != nil || n == 0 {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{"monitors"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID})
	})
}

// Consumer listens to the monitor events of the outbox.
func (s *Outages) Consumer() eventdispatch.Consumer {
	return eventdispatch.Consumer{
		Name:     OutageConsumerName,
		Events:   []string{events.WorkMonitorDown, events.WorkMonitorUp},
		Detached: true,
		Handle:   s.Handle,
	}
}

// Handle brings the request of a monitor in line with its present state, so a
// repeated or late event does no harm.
func (s *Outages) Handle(ctx context.Context, ev events.Event) error {
	if ev.TenantID == nil || ev.EntityUUID == nil || s.inbox == nil {
		return nil
	}
	org := *ev.TenantID
	if err := s.module.Gate(ctx, org); err != nil {
		if errors.Is(err, entitlement.ErrDenied) {
			return nil
		}
		return err
	}
	q := s.projects.q
	m, err := q.GetWorkOutageMonitor(ctx, db.GetWorkOutageMonitorParams{OrganizationID: org, Uuid: *ev.EntityUUID})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !m.LastUp.Valid {
		return nil
	}
	if err != nil {
		return err
	}
	open, err := q.GetOpenWorkOutage(ctx, db.GetOpenWorkOutageParams{OrganizationID: org, MonitorID: m.ID})
	none := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !none {
		return err
	}
	switch {
	case !m.LastUp.Bool && none:
		return s.open(ctx, org, m)
	case m.LastUp.Bool && !none:
		note := fmt.Sprintf("Düzeldi: %s (%s) yeniden yanıt veriyor.", m.ExternalName, m.EnvironmentName)
		return s.inbox.SystemNote(ctx, org, open.ConversationID, note, func(ctx context.Context, tx *convrepository.Tx) error {
			n, err := tx.Q.ResolveWorkOutage(ctx, db.ResolveWorkOutageParams{OrganizationID: org, ID: open.ID})
			if err == nil && n == 0 {
				err = errOutageHandled
			}
			return err
		})
	}
	return nil
}

var errOutageHandled = errors.New("work: the outage is already handled")

func (s *Outages) open(ctx context.Context, org int64, m db.GetWorkOutageMonitorRow) error {
	q := s.projects.q
	setting, err := q.GetWorkOutageSetting(ctx, db.GetWorkOutageSettingParams{OrganizationID: org, ProjectID: m.ProjectID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // off
	}
	if err != nil {
		return err
	}
	subject := fmt.Sprintf("Kesinti: %s (%s)", m.ExternalName, m.EnvironmentName)
	_, err = s.inbox.Create(ctx, org, convusecase.Actor{}, convusecase.CreateInput{
		Contact: setting.ContactUuid, Inbox: setting.InboxUuid, Subject: subject,
		After: func(ctx context.Context, tx *convrepository.Tx, conv db.Conversation) error {
			if err := tx.Q.LockWorkConfigShared(ctx, org); err != nil {
				return err
			}
			p, err := lockOpen(ctx, tx.Q, org, m.ProjectID)
			if err != nil {
				return err
			}
			if err := setRequestProject(ctx, tx.Q, 0, conv, p, nil); err != nil {
				return err
			}
			if err := tx.Q.CreateWorkOutage(ctx, db.CreateWorkOutageParams{OrganizationID: org, MonitorID: m.ID, ConversationID: conv.ID}); err != nil {
				return err
			}
			note := fmt.Sprintf("%s (%s) izleyicisi kesinti bildirdi.", m.ExternalName, m.EnvironmentName)
			if _, err := tx.AppendMessage(ctx, convusecase.SystemNoteMessage(org, conv.ID, note, time.Now().UTC())); err != nil {
				return err
			}
			ev, err := events.NewDomain(events.WorkRequestCreated, org, events.WorkPayload{EntityUUID: conv.Uuid})
			if err != nil {
				return err
			}
			if err := outbox.EnqueueQueries(ctx, tx.Q, ev.WithEntity("work_request", &conv.ID, &conv.Uuid)); err != nil {
				return err
			}
			return audit.Append(ctx, tx.Q, org, audit.Entry{
				Actor: audit.System(), Action: model.RequestResource + ".created", Resource: model.RequestResource,
				ResourceUUID: conv.Uuid, Payload: map[string]any{"project_uuid": p.Uuid.String(), "monitor_link_uuid": m.Uuid.String()},
			})
		},
	})
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &pg) && pg.ConstraintName == "uq_work_monitor_outages_open":
		return nil // another delivery was first
	case errors.Is(err, model.ErrArchived), errors.Is(err, convusecase.ErrChannelClosed), errors.Is(err, pgx.ErrNoRows):
		return nil // the inbox or contact is gone or closed: retrying does not help
	}
	return err
}
