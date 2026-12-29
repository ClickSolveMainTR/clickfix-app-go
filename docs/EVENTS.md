# Domain events (CF-6)

One event stream for every module. Rules, webhooks, analytics, AI triggers,
notifications and audit listen to it.

## Publish

1. Build a typed event from the catalog in `backend/internal/platform/events/domain.go`:

   ```go
   ev, err := events.NewDomain(events.MessageReceived, orgID, events.MessagePayload{...})
   ev = ev.WithActor(userID).WithIdempotencyKey(externalMessageID) // optional
   ```

   Each name has one payload struct and a version. Producers never hand-build
   the map for a catalog event; consumers read it with
   `events.DecodePayload[events.MessagePayload](ev)`.
2. Write it to the outbox **in the same transaction** as the business change:
   `outboxStore.Enqueue(ctx, tx, ev)` (or `outbox.EnqueueQueries(ctx, q.WithTx(tx), ev)`,
   or with the ambient `dbtx.WithTx` context). Rolled back writes never publish.
   `WithIdempotencyKey` makes the event id deterministic, so enqueueing the same
   inbound webhook twice keeps one outbox row.

## Delivery

The outbox publisher (API and worker, `FOR UPDATE SKIP LOCKED`) takes each row and:

1. appends it to `domain_event_log` (once per event id; analytics source),
2. fans it out to durable consumers: one Asynq task per consumer on the
   `events` queue, TaskID `<consumer>:<event id>`,
3. publishes it on the in-process `events.Bus` (fail-soft legacy listeners),
4. marks the row published. Any error in 1-2 retries the row with backoff;
   after 8 attempts it is `failed`.

Delivery is **at least once**. Consumers are idempotent: the worker runs a
consumer inside a transaction that also inserts `(consumer, event_id)` into
`event_consumptions`; a duplicate finds the row and is skipped, a failing
handler rolls back and Asynq retries. After the last retry the event lands in
`event_dead_letters`; `Dispatcher.ReplayDeadLetter(id)` enqueues it again.
Markers older than 30 days are purged daily.

## Consume

Register a consumer in `backend/internal/eventconsumers/registry.go` (API and
worker share the list):

```go
eventdispatch.Consumer{
    Name:   "sla-timers",                 // stable: part of the idempotency key
    Events: []string{"conversation.*", events.MessageReceived},
    Handle: func(ctx context.Context, ev events.Event) error { ... },
}
```

The handler context carries the consumer transaction (`dbtx.Tx(ctx)`):
repositories that use it commit together with the idempotency marker. External
side effects (HTTP, e-mail) must tolerate a rare repeat.

Outgoing webhooks plug in through `eventdispatch.WebhookSink`
(`WebhookConsumer` subscribes it to `events.WebhookEvents()`, the catalog
entries marked `Webhook`). Billing lifecycle events (`subscription.*`) are
named in `catalog.go` by the billing module and are not webhook-exposed.

## Work management (TMS)

Work management events follow the `work.<entity>.<verb>` naming convention
(for example `work.task.created`, `work.task.updated`, `work.request.created`)
and are defined in `backend/internal/platform/events/work.go`. Write them with
outbox `Enqueue` in the same database transaction as the change. Their payload
(`WorkPayload`) carries `entity_uuid` and `changed_fields` with field names
only, never field values.

Team and department structure changes use the same payload: `work.team.*`
(`created`, `updated`, `deleted`, `member_set`, `member_removed`) and
`work.department.*` (`deleted`, `member_added`, `member_removed`). A `work.team.updated`
with `department` or `parent` in `changed_fields` covers the team's whole
branch; its sub-teams get no event of their own. `work.department.deleted`
also ends the direct memberships; its top-level teams get `work.team.updated`.

Projects write `work.project.*` (`created`, `updated`, `archived`, `unarchived`,
`member_set`, `member_removed`). `changed_fields` of `work.project.updated` also
names `departments`, `environments`, `request_targets` (TMS-51), `sla_policy` (TMS-52) and `customers`
(invited, joined or removed; no actor when the customer accepted the invitation).

Tasks write `work.task.*` (`created`, `updated`, `deleted`) with the entity
`work_task`. Deleting a task writes one event for each task below it as well
(TMS-22). Adding or removing a dependency writes `work.task.updated` for both
tasks, with `blocked_by` for the one that waits and `blocks` for the other
(TMS-23). Dispatching a task to a department or withdrawing it writes
`work.task.updated` with `dispatches` (TMS-61).

Comments write `work.comment.*` (`created`, `updated`, `deleted`) with the entity
`work_comment` (TMS-24). Their payload, `WorkCommentPayload`, also carries
`task_uuid` and, in `mentioned_user_ids`, who has to be told: on an update only
the people who were not mentioned before. Comments of a deleted task get no
event of their own.

Files of tasks write `work.attachment.*` (`created`, `quarantined`, `deleted`)
with the entity `work_attachment` (TMS-25). Their payload,
`WorkAttachmentPayload`, carries `task_uuid` and never the name of the file.
Files that go with a deleted task get no event of their own.

Milestones write `work.milestone.*` (`created`, `updated`, `deleted`) with the
entity `work_milestone` (TMS-33). A task that changes milestones also writes
`work.task.updated` with `milestone`.

Wiki pages of departments and projects write `work.page.*` (`created`,
`updated`, `deleted`, `restored`) with the entity `work_page` (TMS-38). Deleting
and restoring cover the pages below. Personal notes write nothing.

Automation rules write `work.automation.*` (`created`, `updated`, `deleted`)
with the entity `work_automation` (TMS-28). `work.task.created` and
`work.task.updated` carry the uuids of the labels that were added in
`added_label_uuids`. A change that a rule makes carries the rules that led to it
in `_automation_trace`, so that rules do not call each other without end.
Integrations write `work.task.external` with `source` and `name` when something
happens to a task outside of the module; only the rules listen to it.

Sprints write `work.sprint.*` (`created`, `updated`, `deleted`, `started`,
`closed`) with the entity `work_sprint` (TMS-32). A task that changes sprints
also writes `work.task.updated` with `sprint`.

The `work.search_index` consumer keeps the search indexes of work management in
step (TMS-76, TMS-77). It follows `work.task.*`, `work.request.*`,
`work.page.*`, `work.channel.message_*`, the project events that change a project
or who may see it, and `conversations.updated` when a subject changes. It reads
the current record instead of trusting the payload. Personal notes write no
event and are indexed by their use case.

Time tracking writes `work.time_entry.*` (`created`, `updated`, `deleted`) with
the entity `work_time_entry`. Deleting a task stops its running timers and
writes `updated` for each (TMS-31).

`work.role.granted` and `work.role.revoked` name the organization, department or
team whose roles changed (`roles` in `changed_fields`), not who got the role.
People may gain or lose everything below that scope.

`work.custom_role.*` (`created`, `updated`, `deleted`) names the custom role of a
department (TMS-9). An update with `permissions` in `changed_fields` changes what
everybody who has the role can do; it never takes away viewing.

When temporary access ends (TMS-12), the cleanup job writes `work.role.revoked`
or `work.project.member_removed` without an actor. It runs every five minutes,
so the event follows the end of the access; a start in the future has no event
of its own.

`work.break_glass.*` (`started`, `revoked`, `expired`) names one use of
break-glass access (TMS-13). The payload has neither the reason nor the person;
`expired` has no actor and follows the end like the events above.

`work.alert.raised` and `work.alert.acknowledged` name an alarm about suspicious
access (TMS-86), not whom it is about; `raised` has no actor.
`work.alert_rule.updated` names the organization, with the rule in
`changed_fields`.

`work.access_request.*` (`created`, `approved`, `rejected`, `cancelled`) names a
request for access to a project (TMS-62), with neither the reasons nor the
people. The request may name a project that does not exist. An approval also
writes `work.project.member_set`; the end of the access is that of any temporary
member.

`work.access_review.*` (TMS-88) is about the quarterly access reviews. `created`
comes from the daily job and has no actor; it, `reviewed` and `completed` name the
review, never the people in it. `settings_updated` names the organization. Access
that is taken away during a review writes `work.role.revoked` or
`work.project.member_removed`.

`work.chat_review.*` (`created`, `approved`, `rejected`, `cancelled`, `revoked`)
names a review of a work channel (TMS-64), never the channel, the people or the
reasons. The end of the access is no event: it ends by the database clock.
Reading is no event either; every read is in the audit log.

`work.portal_account.*` (`created`, `updated`, `deleted`) covers the portal
accounts of customers. An account that goes with its deleted, merged or erased
contact gets no event of its own.

`work.request.*` (`created`, `updated`, `removed`) covers requests: conversations
of a project (TMS-46). The entity is `work_request` with the uuid of the
conversation. Moving to another project is `work.request.updated` with
`project`. A change of the conversation itself, also of its status, writes the
`conversation.*` events only; so do merges and splits, which take the project
along. A customer who opens a request in the support portal (TMS-47) writes
`work.request.created`; their messages are those of the conversation. Mail that
comes into the waiting box of a project (TMS-50) writes `work.request.waiting`; it
is no request until `work.request.created`, and never one after
`work.request.rejected`. Opening, linking or unlinking a task (TMS-51) is
`work.request.updated` with `tasks`; a task that was there already also gets
`work.task.updated` with `requests`. A finished task writes nothing for its requests.

`work.privacy_notice.*` (`published`, `read`) names a version of a privacy notice
(TMS-82). `read` has the user as its actor, and none when a customer read it in
the portal.

`work.subject_request.*` (`created`, `completed`, `cancelled`) names a data subject
request of an employee (TMS-84), never the person. Only `created` has an actor;
`cancelled` means that the person was a member again before the erasure ran.

`work.retention.*` (TMS-83) is about destroying old data. `updated` and
`scheduled` name the organization, `completed` the destruction report. The last
two come from the daily job and have no actor. A destroyed row gets no event of
its own.

Work chat channels write `work.channel.created`, `work.channel.message_created`,
`work.channel.message_updated`, and `work.channel.message_deleted`. Their
payload carries only `entity_uuid` (the channel UUID) and, for message events,
`message_uuid`, never message content.
