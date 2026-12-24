package live

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/eventdispatch"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	// ProjectConsumerName is the durable outbox consumer name for work project live updates.
	ProjectConsumerName = "work.project_live"

	// ChannelConsumerName is the durable outbox consumer name for work channel live updates.
	ChannelConsumerName = "work.channel_live"

	// EventWorkProjectChanged is published to work:{org_uuid}:project:{project_uuid}
	// whenever a project or its memberships/departments/environments/customers change.
	EventWorkProjectChanged = "work.project.changed"

	// EventWorkChannelChanged is published to work:{org_uuid}:channel:{channel_uuid}
	// whenever a channel or its messages change.
	EventWorkChannelChanged = "work.channel.changed"
)

// OrgLookup resolves an internal organization ID to its public UUID.
// *db.Queries satisfies this interface.
type OrgLookup interface {
	GetOrganizationByID(ctx context.Context, id int64) (db.Organization, error)
}

// EventConsumer returns the outbox consumer that publishes work.project.*
// events to the project's Centrifugo channel (TMS-17).
func EventConsumer(pub realtime.Publisher, orgs OrgLookup) eventdispatch.Consumer {
	return eventdispatch.Consumer{
		Name:     ProjectConsumerName,
		Events:   []string{"work.project.*"},
		Detached: true,
		Handle: func(ctx context.Context, ev events.Event) error {
			if pub == nil || orgs == nil || ev.TenantID == nil || *ev.TenantID <= 0 {
				return nil
			}
			projUUID := projectUUID(ev)
			if projUUID == uuid.Nil {
				return nil
			}
			org, err := orgs.GetOrganizationByID(ctx, *ev.TenantID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if org.Uuid == uuid.Nil {
				return nil
			}
			return pub.Publish(ctx, realtime.WorkProjectChannel(org.Uuid, projUUID), realtime.Message{
				Type: EventWorkProjectChanged,
				Data: map[string]any{
					"project_uuid": projUUID.String(),
					"event":        ev.Name,
				},
			})
		},
	}
}

// ChannelEventConsumer returns the outbox consumer that publishes work.channel.*
// events to the channel's Centrifugo channel (TMS-39).
func ChannelEventConsumer(pub realtime.Publisher, orgs OrgLookup) eventdispatch.Consumer {
	return eventdispatch.Consumer{
		Name:     ChannelConsumerName,
		Events:   []string{"work.channel.*"},
		Detached: true,
		Handle: func(ctx context.Context, ev events.Event) error {
			if pub == nil || orgs == nil || ev.TenantID == nil || *ev.TenantID <= 0 {
				return nil
			}
			chUUID := projectUUID(ev)
			if chUUID == uuid.Nil {
				return nil
			}
			org, err := orgs.GetOrganizationByID(ctx, *ev.TenantID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if org.Uuid == uuid.Nil {
				return nil
			}
			return pub.Publish(ctx, realtime.WorkChatChannel(org.Uuid, chUUID), realtime.Message{
				Type: EventWorkChannelChanged,
				Data: map[string]any{
					"channel_uuid": chUUID.String(),
					"event":        ev.Name,
				},
			})
		},
	}
}

func projectUUID(ev events.Event) uuid.UUID {
	if ev.EntityUUID != nil && *ev.EntityUUID != uuid.Nil {
		return *ev.EntityUUID
	}
	payload, err := events.DecodePayload[events.WorkPayload](ev)
	if err == nil && payload.EntityUUID != uuid.Nil {
		return payload.EntityUUID
	}
	return uuid.Nil
}
