# Realtime channels and presence (CF-10)

Centrifugo carries every live update. Clients never subscribe on their own
(`allow_subscribe_for_client: false`): the BFF asks
`POST /v1/realtime/subscription-token` per channel and the API checks access.
Only the backend publishes (`allow_publish_for_client: false`).

| Channel | Who may subscribe | What is published |
|---|---|---|
| `user:{user_uuid}` | that user | notifications (in-app mirror) |
| `org:{org_uuid}` | members of the organization | `presence.changed` (`user_uuid`, `status`, `last_seen_at`); Centrifugo presence + join/leave |
| `inbox:{org_uuid}` | members with `tenant.conversations.read` | inbox list changes (CF-43) |
| `conversation:{uuid}` | members of the owning organization with `tenant.conversations.read` | `conversation.typing`; Centrifugo presence = who has it open |
| `widget:{instance}.{visitor hash}` | the widget visitor (anonymous connection; token issued by the widget module, `widget.VisitorChannel`, CF-55) | replies to the visitor |

Authorization is a chain of `realtime.ChannelAuthorizer`s built in
`httpserver`: `presence.Authorizer` (org, conversation) → `inbox.Authorizer`
→ auth use case (`user:`, `system.notifications`). Unknown channels fail closed.

The connection token carries `info.name`, so presence lists and join/leave
events show names without another request.

## Presence

`agent_presence` holds `status` (what teammates see) and `manual_status`
(what the agent picked) per organization member.

- `PUT /v1/tenant/presence/me` sets the status (`online`, `away`, `busy`, `offline`).
- `POST /v1/tenant/presence/heartbeat` every 30 s while the panel is open. The
  first heartbeat (or the first after an idle sweep) restores the picked status.
- The worker's `app:presence:sweep` (every minute) turns agents without a
  heartbeat for 3 minutes offline. A dropped socket alone never does.
- Every real change publishes `presence.changed` on `org:{uuid}` and writes the
  `agent.presence_changed` domain event (routing can react to it).

## Typing

`POST /v1/tenant/realtime/typing {conversation_uuid, state: start|stop}`: the
client asks, the API checks the conversation belongs to the organization,
rate limits (`start` once per 2 s per user and conversation) and publishes
`conversation.typing`. Clients never publish to Centrifugo directly.

## Frontend

`@/features/presence`: `useTeamPresence()`, `useMyPresence()` (heartbeat +
status menu, mounted by the sidebar user card), `useConversationViewers(uuid)`,
`useTyping(uuid)` (`typing`, `notifyTyping()`). Generic `useChannel` and
`usePresence` live in `@/hooks/use-realtime`; channel names come from
`RealtimeChannels`.

## Work module channels

The `work` namespace carries live updates for projects, tasks, and work chat
channels. Clients never subscribe or publish directly, and backend publication
is the only write path.

| Channel | Who may subscribe |
|---|---|
| `work:{org_uuid}:project:{project_uuid}` | Organization members with `tenant.work.access`, the work module enabled for the organization, and `can_view` on the project (no super admin bypass) |
| `work:{org_uuid}:task:{task_uuid}` | Same as the project channel, checked against the task's owning project |
| `work:{org_uuid}:channel:{channel_uuid}` | Organization members with `tenant.work.access`, the work module enabled for the organization, and `member` on the department/team or `can_view` on the project (no super admin bypass) |

Outbox consumer `work.project_live` (`backend/internal/modules/work/live`)
subscribes to `work.project.*` domain events and publishes
`{type: "work.project.changed", data: {project_uuid, event}}` to
`work:{org_uuid}:project:{project_uuid}`. Outbox consumer `work.channel_live`
subscribes to `work.channel.*` domain events and publishes
`{type: "work.channel.changed", data: {channel_uuid, event}}` to
`work:{org_uuid}:channel:{channel_uuid}`. Payloads carry only the type and
identifiers, never names, message bodies, or field values.
