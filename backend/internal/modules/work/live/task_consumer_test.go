package live

import (
	"context"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeTaskLookup struct {
	fakeOrgLookup
	tasks map[uuid.UUID]db.GetWorkTaskLiveRow
}

func (l fakeTaskLookup) GetWorkTaskLive(_ context.Context, arg db.GetWorkTaskLiveParams) (db.GetWorkTaskLiveRow, error) {
	row, ok := l.tasks[arg.Uuid]
	if !ok {
		return db.GetWorkTaskLiveRow{}, pgx.ErrNoRows
	}
	return row, nil
}

func TestTaskEventConsumer(t *testing.T) {
	t.Parallel()

	const orgID int64 = 42
	org, project, task, parent := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	lookup := fakeTaskLookup{
		fakeOrgLookup: fakeOrgLookup{orgs: map[int64]db.Organization{orgID: {Uuid: org}}},
		tasks: map[uuid.UUID]db.GetWorkTaskLiveRow{
			task: {ProjectUuid: project, ParentUuid: pgtype.UUID{Bytes: parent, Valid: true}},
		},
	}
	channels := []string{
		realtime.WorkTaskChannel(org, task),
		realtime.WorkTaskChannel(org, parent),
		realtime.WorkProjectChannel(org, project),
	}

	for name, payload := range map[string]any{
		events.WorkTaskUpdated:       events.WorkPayload{EntityUUID: task},
		events.WorkCommentCreated:    events.WorkCommentPayload{EntityUUID: uuid.New(), TaskUUID: task},
		events.WorkAttachmentDeleted: events.WorkAttachmentPayload{EntityUUID: uuid.New(), TaskUUID: task},
	} {
		ev, err := events.NewDomain(name, orgID, payload)
		if err != nil {
			t.Fatal(err)
		}
		pub := &fakePublisher{}
		if err := TaskEventConsumer(pub, lookup).Handle(context.Background(), ev); err != nil {
			t.Fatal(err)
		}
		if len(pub.calls) != len(channels) {
			t.Fatalf("%s: published %d times, want %d", name, len(pub.calls), len(channels))
		}
		for i, call := range pub.calls {
			want := EventWorkTaskChanged
			if i == 2 {
				want = EventWorkTasksChanged
			}
			if call.channel != channels[i] || call.msg.Type != want {
				t.Fatalf("%s: publication %d = %s %s", name, i, call.channel, call.msg.Type)
			}
		}
	}

	ev, err := events.NewDomain(events.WorkTaskDeleted, orgID, events.WorkPayload{EntityUUID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	pub := &fakePublisher{}
	if err := TaskEventConsumer(pub, lookup).Handle(context.Background(), ev); err != nil || len(pub.calls) != 0 {
		t.Fatalf("unknown task: err %v, published %d times", err, len(pub.calls))
	}
}
