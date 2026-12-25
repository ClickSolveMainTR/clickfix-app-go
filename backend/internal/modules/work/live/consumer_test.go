package live

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type publishedCall struct {
	channel string
	msg     realtime.Message
}

type fakePublisher struct {
	calls []publishedCall
	err   error
}

func (p *fakePublisher) Publish(_ context.Context, channel string, data any) error {
	if p.err != nil {
		return p.err
	}
	msg, ok := data.(realtime.Message)
	if !ok {
		return errors.New("unexpected payload type")
	}
	p.calls = append(p.calls, publishedCall{channel: channel, msg: msg})
	return nil
}

type fakeOrgLookup struct {
	orgs map[int64]db.Organization
	err  error
}

func (l fakeOrgLookup) GetOrganizationByID(_ context.Context, id int64) (db.Organization, error) {
	if l.err != nil {
		return db.Organization{}, l.err
	}
	org, ok := l.orgs[id]
	if !ok {
		return db.Organization{}, pgx.ErrNoRows
	}
	return org, nil
}

func TestEventConsumer(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	const orgID int64 = 42
	orgUUID := uuid.New()
	projUUID := uuid.New()
	projID := int64(99)

	orgs := fakeOrgLookup{
		orgs: map[int64]db.Organization{
			orgID: {ID: orgID, Uuid: orgUUID},
		},
	}

	makeDomainEvent := func(name string, changed ...string) events.Event {
		ev, err := events.NewDomain(name, orgID, events.WorkPayload{
			EntityUUID:    projUUID,
			ChangedFields: changed,
		})
		if err != nil {
			t.Fatalf("NewDomain(%s): %v", name, err)
		}
		return ev.WithEntity("work_project", &projID, &projUUID)
	}

	payloadOnlyEvent := func(name string) events.Event {
		ev, err := events.NewDomain(name, orgID, events.WorkPayload{
			EntityUUID: projUUID,
		})
		if err != nil {
			t.Fatalf("NewDomain(%s): %v", name, err)
		}
		return ev
	}

	publishErr := errors.New("centrifugo down")
	lookupErr := errors.New("db unavailable")

	tests := []struct {
		name      string
		pubNil    bool
		orgs      OrgLookup
		pubErr    error
		ev        events.Event
		wantCalls []publishedCall
		wantErr   error
	}{
		{
			name: "publishes on work.project.created",
			orgs: orgs,
			ev:   makeDomainEvent(events.WorkProjectCreated),
			wantCalls: []publishedCall{{
				channel: realtime.WorkProjectChannel(orgUUID, projUUID),
				msg: realtime.Message{
					Type: EventWorkProjectChanged,
					Data: map[string]any{
						"project_uuid": projUUID.String(),
						"event":        events.WorkProjectCreated,
					},
				},
			}},
		},
		{
			name: "publishes only type and identifiers on work.project.updated",
			orgs: orgs,
			ev:   makeDomainEvent(events.WorkProjectUpdated, "name", "environments"),
			wantCalls: []publishedCall{{
				channel: realtime.WorkProjectChannel(orgUUID, projUUID),
				msg: realtime.Message{
					Type: EventWorkProjectChanged,
					Data: map[string]any{
						"project_uuid": projUUID.String(),
						"event":        events.WorkProjectUpdated,
					},
				},
			}},
		},
		{
			name: "publishes on work.project.archived",
			orgs: orgs,
			ev:   makeDomainEvent(events.WorkProjectArchived),
			wantCalls: []publishedCall{{
				channel: realtime.WorkProjectChannel(orgUUID, projUUID),
				msg: realtime.Message{
					Type: EventWorkProjectChanged,
					Data: map[string]any{
						"project_uuid": projUUID.String(),
						"event":        events.WorkProjectArchived,
					},
				},
			}},
		},
		{
			name: "publishes on work.project.unarchived",
			orgs: orgs,
			ev:   makeDomainEvent(events.WorkProjectUnarchived),
			wantCalls: []publishedCall{{
				channel: realtime.WorkProjectChannel(orgUUID, projUUID),
				msg: realtime.Message{
					Type: EventWorkProjectChanged,
					Data: map[string]any{
						"project_uuid": projUUID.String(),
						"event":        events.WorkProjectUnarchived,
					},
				},
			}},
		},
		{
			name: "publishes on work.project.member_set",
			orgs: orgs,
			ev:   makeDomainEvent(events.WorkProjectMemberSet, "members"),
			wantCalls: []publishedCall{{
				channel: realtime.WorkProjectChannel(orgUUID, projUUID),
				msg: realtime.Message{
					Type: EventWorkProjectChanged,
					Data: map[string]any{
						"project_uuid": projUUID.String(),
						"event":        events.WorkProjectMemberSet,
					},
				},
			}},
		},
		{
			name: "publishes on work.project.member_removed",
			orgs: orgs,
			ev:   makeDomainEvent(events.WorkProjectMemberRemoved, "members"),
			wantCalls: []publishedCall{{
				channel: realtime.WorkProjectChannel(orgUUID, projUUID),
				msg: realtime.Message{
					Type: EventWorkProjectChanged,
					Data: map[string]any{
						"project_uuid": projUUID.String(),
						"event":        events.WorkProjectMemberRemoved,
					},
				},
			}},
		},
		{
			name: "falls back to payload entity_uuid when EntityUUID is nil",
			orgs: orgs,
			ev:   payloadOnlyEvent(events.WorkProjectUpdated),
			wantCalls: []publishedCall{{
				channel: realtime.WorkProjectChannel(orgUUID, projUUID),
				msg: realtime.Message{
					Type: EventWorkProjectChanged,
					Data: map[string]any{
						"project_uuid": projUUID.String(),
						"event":        events.WorkProjectUpdated,
					},
				},
			}},
		},
		{
			name: "uses EntityUUID when payload is empty",
			orgs: orgs,
			ev:   events.New(events.WorkProjectUpdated).WithOrganization(orgID).WithEntity("work_project", &projID, &projUUID),
			wantCalls: []publishedCall{{
				channel: realtime.WorkProjectChannel(orgUUID, projUUID),
				msg: realtime.Message{
					Type: EventWorkProjectChanged,
					Data: map[string]any{
						"project_uuid": projUUID.String(),
						"event":        events.WorkProjectUpdated,
					},
				},
			}},
		},
		{
			name:   "nil publisher does nothing",
			pubNil: true,
			orgs:   orgs,
			ev:     makeDomainEvent(events.WorkProjectUpdated),
		},
		{
			name: "nil org lookup does nothing",
			orgs: nil,
			ev:   makeDomainEvent(events.WorkProjectUpdated),
		},
		{
			name: "missing tenant does nothing",
			orgs: orgs,
			ev:   events.New(events.WorkProjectUpdated).WithEntity("work_project", &projID, &projUUID),
		},
		{
			name: "missing project uuid does nothing",
			orgs: orgs,
			ev:   events.New(events.WorkProjectUpdated).WithOrganization(orgID),
		},
		{
			name: "unknown organization does nothing",
			orgs: fakeOrgLookup{orgs: map[int64]db.Organization{}},
			ev:   makeDomainEvent(events.WorkProjectUpdated),
		},
		{
			name:    "org lookup error is returned",
			orgs:    fakeOrgLookup{err: lookupErr},
			ev:      makeDomainEvent(events.WorkProjectUpdated),
			wantErr: lookupErr,
		},
		{
			name:    "publisher error is returned",
			orgs:    orgs,
			pubErr:  publishErr,
			ev:      makeDomainEvent(events.WorkProjectUpdated),
			wantErr: publishErr,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pub := &fakePublisher{err: tc.pubErr}
			var p realtime.Publisher = pub
			if tc.pubNil {
				p = nil
			}
			consumer := EventConsumer(p, tc.orgs)
			err := consumer.Handle(ctx, tc.ev)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if !reflect.DeepEqual(pub.calls, tc.wantCalls) {
				t.Fatalf("calls = %#v, want %#v", pub.calls, tc.wantCalls)
			}
		})
	}
}

func TestChannelEventConsumer(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	const orgID int64 = 42
	orgUUID := uuid.New()
	chUUID := uuid.New()
	msgUUID := uuid.New()
	chID := int64(77)

	orgs := fakeOrgLookup{
		orgs: map[int64]db.Organization{
			orgID: {ID: orgID, Uuid: orgUUID},
		},
	}

	makeChannelEvent := func(name string, withMsg bool) events.Event {
		var m *uuid.UUID
		if withMsg {
			m = &msgUUID
		}
		ev, err := events.NewDomain(name, orgID, events.WorkPayload{
			EntityUUID:  chUUID,
			MessageUUID: m,
		})
		if err != nil {
			t.Fatalf("NewDomain(%s): %v", name, err)
		}
		return ev.WithEntity("work_channel", &chID, &chUUID)
	}

	for _, tc := range []struct {
		name    string
		withMsg bool
	}{
		{name: events.WorkChannelCreated, withMsg: false},
		{name: events.WorkChannelMessageCreated, withMsg: true},
		{name: events.WorkChannelMessageUpdated, withMsg: true},
		{name: events.WorkChannelMessageDeleted, withMsg: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pub := &fakePublisher{}
			consumer := ChannelEventConsumer(pub, orgs)
			if err := consumer.Handle(ctx, makeChannelEvent(tc.name, tc.withMsg)); err != nil {
				t.Fatalf("Handle(%s): %v", tc.name, err)
			}
			want := []publishedCall{{
				channel: realtime.WorkChatChannel(orgUUID, chUUID),
				msg: realtime.Message{
					Type: EventWorkChannelChanged,
					Data: map[string]any{
						"channel_uuid": chUUID.String(),
						"event":        tc.name,
					},
				},
			}}
			if !reflect.DeepEqual(pub.calls, want) {
				t.Fatalf("calls = %#v, want %#v", pub.calls, want)
			}
		})
	}
}
