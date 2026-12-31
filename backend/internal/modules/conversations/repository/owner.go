package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/ownership"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/model"
)

// Conversation ownership (MCF-14). The AI decides with it only in an
// organization whose owner_rule is on (MCF-15); elsewhere it is recorded in
// shadow and the old rule (an assignee, or any message of a person) holds.

// EventOwnerChanged is the timeline event and the audit action's suffix.
const EventOwnerChanged = "owner_changed"

// Own applies e to the owner of conv, which must be the current row, locked
// by this transaction. A change is written to the timeline and the audit
// log; the returned messages are the timeline entries to publish. An event
// that changes nothing writes nothing, except HandToAI: the AI starts anew. actorID 0 is the system or the AI.
func (t *Tx) Own(ctx context.Context, conv db.Conversation, e ownership.Event, actorID int64) (db.Conversation, []db.Message, error) {
	cur := ownership.State{
		Owner:  ownership.Owner(conv.OwnerType),
		Closed: conv.Status == model.StatusResolved || conv.Status == model.StatusClosed,
	}
	next, err := ownership.Next(cur, e)
	if err != nil {
		return conv, nil, err
	}
	if next.Owner == cur.Owner && e != ownership.HandToAI {
		return conv, nil, nil
	}
	conv, err = t.Q.SetConversationOwner(ctx, db.SetConversationOwnerParams{
		OwnerType: string(next.Owner), ChangedBy: optInt8(actorID), OrganizationID: conv.OrganizationID, ID: conv.ID,
	})
	if err != nil {
		return conv, nil, fmt.Errorf("conversations: set owner: %w", err)
	}
	attrs := map[string]any{"event": EventOwnerChanged, "from": cur.Owner, "to": next.Owner, "cause": e, "actor_uuid": nil, "actor_name": ""}
	if actorID != 0 {
		u, err := t.Q.GetUserByID(ctx, actorID)
		if err != nil {
			return conv, nil, fmt.Errorf("conversations: owner actor: %w", err)
		}
		attrs["actor_uuid"], attrs["actor_name"] = u.Uuid, strings.TrimSpace(u.Name+" "+u.Surname)
	}
	raw, err := json.Marshal(attrs)
	if err != nil {
		return conv, nil, err
	}
	app, err := t.AppendMessage(ctx, NewMessage{
		OrganizationID: conv.OrganizationID, ConversationID: conv.ID, Direction: model.DirectionInternal,
		SenderType: model.SenderSystem, SenderUserID: actorID, Kind: model.KindEvent, Attributes: raw,
	})
	if err != nil {
		return conv, nil, err
	}
	payload, err := json.Marshal(map[string]any{"from": cur.Owner, "to": next.Owner, "cause": e})
	if err != nil {
		return conv, nil, err
	}
	if _, err = t.Q.InsertActivityEvent(ctx, db.InsertActivityEventParams{
		ActorUserID: optInt8(actorID), Action: "conversations." + EventOwnerChanged, Resource: "conversations",
		ResourceUuid: pgtype.UUID{Bytes: conv.Uuid, Valid: true}, Payload: payload, OrganizationID: optInt8(conv.OrganizationID),
	}); err != nil {
		return conv, nil, fmt.Errorf("conversations: audit owner: %w", err)
	}
	return app.Conversation, []db.Message{app.Message}, nil
}

// Disown records that the assignment of conv was removed. A person who
// already wrote to the customer keeps the conversation.
func (t *Tx) Disown(ctx context.Context, conv db.Conversation, actorID int64) (db.Conversation, []db.Message, error) {
	if conv.OwnerType != string(ownership.Human) {
		return conv, nil, nil
	}
	wrote, err := t.PersonWrote(ctx, conv)
	if err != nil || wrote {
		return conv, nil, err
	}
	return t.Own(ctx, conv, ownership.Unassigned, actorID)
}

// CarryOwner gives into, which took messages of from (merge, split), the
// owner those messages mean. personWrote: a person wrote one of them.
func (t *Tx) CarryOwner(ctx context.Context, from, into db.Conversation, personWrote bool, actorID int64) (db.Conversation, []db.Message, error) {
	event := ownership.AgentReplied
	switch {
	case from.OwnerType == string(ownership.AI):
		// Also when a person wrote long ago: they gave it back to the AI.
		event = ownership.AIReplied
	case !personWrote:
		return into, nil, nil
	}
	out, timeline, err := t.Own(ctx, into, event, actorID)
	if errors.Is(err, ownership.ErrTransition) {
		// A person's or a closed conversation does not become the AI's.
		return into, nil, nil
	}
	return out, timeline, err
}

// PersonWrote reports whether a person ever wrote to the customer in conv.
func (t *Tx) PersonWrote(ctx context.Context, conv db.Conversation) (bool, error) {
	return t.Q.AIAgentHumanSince(ctx, db.AIAgentHumanSinceParams{OrganizationID: conv.OrganizationID, ConversationID: conv.ID})
}

// OwnerBackfill configures BackfillOwners.
type OwnerBackfill struct {
	// Apply writes; otherwise the owners are only counted.
	Apply bool
	// Batch is how many ids one statement covers (default 500).
	Batch int64
	// Pause is the wait between batches.
	Pause time.Duration
}

// OwnerCounts is what the backfill found and wrote.
type OwnerCounts struct{ Human, AI, None, Written int64 }

// BackfillOwners records the owner of an organization's conversations that
// have none recorded, by the old rule (MCF-14). Each batch commits on its
// own, so it can be stopped and run again. It writes no timeline or audit
// entries: nothing changed hands. The counts so far are returned with an
// error too.
func (s *Store) BackfillOwners(ctx context.Context, orgID int64, opt OwnerBackfill) (OwnerCounts, error) {
	if opt.Batch <= 0 {
		opt.Batch = 500
	}
	var out OwnerCounts
	ids, err := s.q.ConversationOwnerBackfillRange(ctx, orgID)
	if err != nil || ids.Conversations == 0 {
		return out, err
	}
	for first := ids.FirstID; first <= ids.LastID; first += opt.Batch {
		row, err := s.q.BackfillConversationOwners(ctx, db.BackfillConversationOwnersParams{
			OrganizationID: orgID, FirstID: first, LastID: min(first+opt.Batch-1, ids.LastID), Apply: opt.Apply,
		})
		if err != nil {
			return out, fmt.Errorf("conversations: backfill owners from id %d: %w", first, err)
		}
		out.Human += row.Human
		out.AI += row.Ai
		out.None += row.Nobody
		out.Written += row.Written
		if row.Human+row.Ai+row.Nobody == 0 {
			continue // ids of other organizations
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(opt.Pause):
		}
	}
	return out, nil
}

// Errors of SetOwnerRule.
var (
	ErrNoAgentConfig = errors.New("conversations: the organization has no AI agent settings")
	ErrOwnersMissing = errors.New("conversations: owners are missing; run the backfill first")
)

// SetOwnerRule turns the organization's owner rule on or off (MCF-15). It
// does not go on while answered conversations have no recorded owner.
func (s *Store) SetOwnerRule(ctx context.Context, orgID int64, on bool) error {
	if on {
		left, err := s.BackfillOwners(ctx, orgID, OwnerBackfill{})
		if err != nil {
			return err
		}
		if n := left.Human + left.AI; n > 0 {
			return fmt.Errorf("%w (%d conversations)", ErrOwnersMissing, n)
		}
	}
	n, err := s.q.SetOwnerRule(ctx, db.SetOwnerRuleParams{OwnerRule: on, OrganizationID: orgID})
	if err != nil {
		return fmt.Errorf("conversations: set owner rule: %w", err)
	}
	if n == 0 {
		return ErrNoAgentConfig
	}
	return nil
}
