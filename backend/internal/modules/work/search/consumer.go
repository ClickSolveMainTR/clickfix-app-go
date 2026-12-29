package search

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/eventdispatch"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/queue"
	"github.com/google/uuid"
)

// ConsumerName is the durable outbox consumer name of the index.
const ConsumerName = "work.search_index"

// batch is how many records of a project are written at once.
const batch = 200

// Consumer returns the outbox consumer that follows the indexed records. An
// error is retried: labels that stay old would show a private project.
func (x *Index) Consumer() eventdispatch.Consumer {
	return eventdispatch.Consumer{
		Name: ConsumerName,
		Events: []string{
			events.WorkTaskCreated, events.WorkTaskUpdated, events.WorkTaskDeleted,
			events.WorkProjectCreated, events.WorkProjectUpdated, events.WorkProjectMemberSet, events.WorkProjectMemberRemoved,
			events.WorkRequestCreated, events.WorkRequestUpdated, events.WorkRequestRemoved,
			events.WorkPageCreated, events.WorkPageUpdated, events.WorkPageDeleted, events.WorkPageRestored,
			events.WorkChannelMessageCreated, events.WorkChannelMessageUpdated, events.WorkChannelMessageDeleted,
			events.ConversationsUpdated,
		},
		Queue:    queue.QueueSearch,
		Timeout:  15 * time.Minute, // a project with many tasks
		Detached: true,
		Handle:   x.handle,
	}
}

func (x *Index) handle(ctx context.Context, ev events.Event) error {
	if ev.Name == events.ConversationsUpdated {
		return x.subjectChanged(ctx, ev)
	}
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
		return x.sync(ctx, SpecTasks, x.tasks, one(id), id)
	case events.WorkRequestCreated, events.WorkRequestUpdated, events.WorkRequestRemoved:
		return x.sync(ctx, SpecRequests, x.requests, one(id), id)
	case events.WorkPageCreated, events.WorkPageUpdated, events.WorkPageDeleted, events.WorkPageRestored:
		return x.syncBranch(ctx, ev, id)
	case events.WorkChannelMessageCreated, events.WorkChannelMessageUpdated, events.WorkChannelMessageDeleted:
		if payload.MessageUUID == nil {
			return fmt.Errorf("work search: %s names no message", ev.Name)
		}
		return x.sync(ctx, SpecMessages, x.messages, one(*payload.MessageUUID), *payload.MessageUUID)
	}
	if err := x.sync(ctx, SpecProjects, x.projects, one(id), id); err != nil {
		return err
	}
	if !movesTasks(ev.Name, payload.ChangedFields) {
		return nil
	}
	if err := x.syncProject(ctx, SpecTasks, x.tasks, id); err != nil {
		return err
	}
	if err := x.syncProject(ctx, SpecRequests, x.requests, id); err != nil {
		return err
	}
	return x.syncProject(ctx, SpecPages, x.wikiPages, id)
}

// fetcher reads a page of the documents of one spec.
type fetcher func(context.Context, page) ([]searchengine.Document, int64, error)

// sync writes the records of p and removes those of ids that are gone.
func (x *Index) sync(ctx context.Context, spec string, fetch fetcher, p page, ids ...uuid.UUID) error {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = id.String()
	}
	return x.Indexer.Sync(ctx, spec, func(ctx context.Context) ([]searchengine.Document, error) {
		docs, _, err := fetch(ctx, p)
		return docs, err
	}, names...)
}

// syncBranch writes a wiki page and everything below it: they go to the trash
// and come back together.
func (x *Index) syncBranch(ctx context.Context, ev events.Event, id uuid.UUID) error {
	if ev.TenantID == nil {
		return fmt.Errorf("work search: %s names no organization", ev.Name)
	}
	ids, err := x.q.ListWorkPageBranch(ctx, db.ListWorkPageBranchParams{OrganizationID: *ev.TenantID, Uuid: id})
	if err != nil || len(ids) == 0 {
		return err
	}
	return x.sync(ctx, SpecPages, x.wikiPages, page{limit: len(ids), uuids: ids}, ids...)
}

// subjectChanged writes a request again when its conversation is renamed.
func (x *Index) subjectChanged(ctx context.Context, ev events.Event) error {
	if change, _ := ev.Payload["change"].(string); change != "subject_changed" {
		return nil
	}
	if ev.EntityUUID == nil {
		return fmt.Errorf("work search: %s names no record", ev.Name)
	}
	return x.sync(ctx, SpecRequests, x.requests, one(*ev.EntityUUID), *ev.EntityUUID)
}

// movesTasks reports whether a project event changes the documents of its
// tasks, requests and wiki pages: their labels, or the name and key they show.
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

// syncProject writes every record of a project in one index again.
func (x *Index) syncProject(ctx context.Context, spec string, fetch fetcher, project uuid.UUID) error {
	for after := int64(0); ; {
		last, n := after, 0
		err := x.Indexer.Sync(ctx, spec, func(ctx context.Context) ([]searchengine.Document, error) {
			docs, end, err := fetch(ctx, page{after: after, limit: batch, project: key(project)})
			last, n = end, len(docs)
			return docs, err
		})
		if err != nil || n < batch {
			return err
		}
		after = last
	}
}
