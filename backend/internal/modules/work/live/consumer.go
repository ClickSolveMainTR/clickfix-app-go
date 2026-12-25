package live

import (
	"context"
	"errors"
	"strings"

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

	// TaskConsumerName is the durable outbox consumer name for work task live updates.
	TaskConsumerName = "work.task_live"

	// EventWorkTaskChanged is published to work:{org_uuid}:task:{task_uuid}
	// whenever a task, its comments or its files change.
	EventWorkTaskChanged = "work.task.changed"

	// EventWorkTasksChanged is published to the project channel so that the
	// task list of the project is read again.
	EventWorkTasksChanged = "work.tasks.changed"
)

// OrgLookup resolves an internal organization ID to its public UUID.
// *db.Queries satisfies this interface.
type OrgLookup interface {
	GetOrganizationByID(ctx context.Context, id int64) (db.Organization, error)
}

// Lookup is what the consumers read. *db.Queries satisfies it.
type Lookup interface {
	OrgLookup
	GetWorkTaskLive(ctx context.Context, arg db.GetWorkTaskLiveParams) (db.GetWorkTaskLiveRow, error)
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

// TaskEventConsumer returns the outbox consumer that tells open task screens
// and task lists about task, comment and file events (TMS-17). Messages carry
// identifiers only; the screens read the data again with their own access.
func TaskEventConsumer(pub realtime.Publisher, lookup Lookup) eventdispatch.Consumer {
	return eventdispatch.Consumer{
		Name:     TaskConsumerName,
		Events:   []string{"work.task.*", "work.comment.*", "work.attachment.*"},
		Detached: true,
		Handle: func(ctx context.Context, ev events.Event) error {
			if pub == nil || lookup == nil || ev.TenantID == nil || *ev.TenantID <= 0 {
				return nil
			}
			task := taskUUID(ev)
			if task == uuid.Nil {
				return nil
			}
			org, err := lookup.GetOrganizationByID(ctx, *ev.TenantID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if org.Uuid == uuid.Nil {
				return nil
			}
			at, err := lookup.GetWorkTaskLive(ctx, db.GetWorkTaskLiveParams{OrganizationID: *ev.TenantID, Uuid: task})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			msg := realtime.Message{
				Type: EventWorkTaskChanged,
				Data: map[string]any{"task_uuid": task.String(), "event": ev.Name},
			}
			// The parent lists its subtasks.
			channels := []string{realtime.WorkTaskChannel(org.Uuid, task)}
			if at.ParentUuid.Valid {
				channels = append(channels, realtime.WorkTaskChannel(org.Uuid, at.ParentUuid.Bytes))
			}
			for _, channel := range channels {
				if err := pub.Publish(ctx, channel, msg); err != nil {
					return err
				}
			}
			msg.Type = EventWorkTasksChanged
			return pub.Publish(ctx, realtime.WorkProjectChannel(org.Uuid, at.ProjectUuid), msg)
		},
	}
}

// taskUUID is the task an event is about: comment and file events name it in
// their payload, task events are the task itself.
func taskUUID(ev events.Event) uuid.UUID {
	if strings.HasPrefix(ev.Name, "work.task.") {
		return projectUUID(ev)
	}
	if strings.HasPrefix(ev.Name, "work.attachment.") {
		payload, err := events.DecodePayload[events.WorkAttachmentPayload](ev)
		if err != nil {
			return uuid.Nil
		}
		return payload.TaskUUID
	}
	payload, err := events.DecodePayload[events.WorkCommentPayload](ev)
	if err != nil {
		return uuid.Nil
	}
	return payload.TaskUUID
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
