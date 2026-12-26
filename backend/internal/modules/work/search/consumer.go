package search

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/eventdispatch"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/queue"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ConsumerName is the durable outbox consumer name of the index.
const ConsumerName = "work.search_index"

// batch is how many tasks of a project are written at once.
const batch = 200

// Consumer returns the outbox consumer that follows tasks and projects. An
// error is retried: labels that stay old would show a private project.
func (x *Index) Consumer() eventdispatch.Consumer {
	return eventdispatch.Consumer{
		Name: ConsumerName,
		Events: []string{
			events.WorkTaskCreated, events.WorkTaskUpdated, events.WorkTaskDeleted,
			events.WorkProjectCreated, events.WorkProjectUpdated, events.WorkProjectMemberSet, events.WorkProjectMemberRemoved,
		},
		Queue:    queue.QueueSearch,
		Timeout:  15 * time.Minute, // a project with many tasks
		Detached: true,
		Handle:   x.handle,
	}
}

func (x *Index) handle(ctx context.Context, ev events.Event) error {
	payload, err := events.DecodePayload[events.WorkPayload](ev)
	if err != nil {
		return err
	}
	id := payload.EntityUUID
	if id == uuid.Nil {
		return fmt.Errorf("work search: %s names no record", ev.Name)
	}
	switch ev.Name {
	case events.WorkTaskCreated, events.WorkTaskUpdated, events.WorkTaskDeleted:
		return x.Indexer.Sync(ctx, SpecTasks, func(ctx context.Context) ([]searchengine.Document, error) {
			docs, _, err := x.tasks(ctx, one(id), pgtype.UUID{})
			return docs, err
		}, id.String())
	}
	if err := x.Indexer.Sync(ctx, SpecProjects, func(ctx context.Context) ([]searchengine.Document, error) {
		docs, _, err := x.projects(ctx, one(id))
		return docs, err
	}, id.String()); err != nil {
		return err
	}
	if !movesTasks(ev.Name, payload.ChangedFields) {
		return nil
	}
	return x.syncTasks(ctx, id)
}

// movesTasks reports whether a project event changes the documents of its
// tasks: their labels, or the name and key they show.
func movesTasks(name string, changed []string) bool {
	switch name {
	case events.WorkProjectMemberSet, events.WorkProjectMemberRemoved:
		return true
	case events.WorkProjectUpdated:
		return slices.ContainsFunc(changed, func(f string) bool {
			return f == "privacy" || f == "owner_department" || f == "name" || f == "key"
		})
	}
	return false
}

// syncTasks writes every task of a project again.
func (x *Index) syncTasks(ctx context.Context, project uuid.UUID) error {
	for after := int64(0); ; {
		last, n := after, 0
		err := x.Indexer.Sync(ctx, SpecTasks, func(ctx context.Context) ([]searchengine.Document, error) {
			docs, end, err := x.tasks(ctx, page{after: after, limit: batch}, key(project))
			last, n = end, len(docs)
			return docs, err
		})
		if err != nil || n < batch {
			return err
		}
		after = last
	}
}
