// Package ownership holds the rules of who answers a conversation (MCF-13):
// nobody yet, a person or the AI. It is pure; the caller locks the
// conversation, persists the result and records the change.
//
// Two things leave the owner alone and are no events here. A handoff notice:
// the AI keeps the conversation while the team is awaited, which the notice
// itself records. A team assignment: it only routes.
package ownership

import (
	"errors"
	"fmt"
)

// Owner is who answers a conversation (conversations.owner_type).
type Owner string

// Owners.
const (
	None  Owner = "none"
	Human Owner = "human"
	AI    Owner = "ai"
)

// Valid reports whether o is a known owner.
func (o Owner) Valid() bool { return o == None || o == Human || o == AI }

// State is a conversation's ownership. Closed: the conversation is resolved
// or closed.
type State struct {
	Owner  Owner
	Closed bool
}

// Event is what happens to a conversation.
type Event string

// Events.
const (
	// AIReplied: an answer of the AI went to the customer.
	AIReplied Event = "ai_replied"
	// AgentReplied: a person wrote to the customer, here or in the channel's
	// own app.
	AgentReplied Event = "agent_replied"
	// AssignedUser: the conversation was assigned to a person.
	AssignedUser Event = "assigned_user"
	// Unassigned: a person's assignment was removed and no person ever wrote
	// to the customer (the caller checks), so nobody answers now.
	Unassigned Event = "unassigned"
	// HandToAI: a teammate gave the conversation to the AI.
	HandToAI Event = "hand_to_ai"
	// Reopened and Closed follow the conversation's status.
	Reopened Event = "reopened"
	Closed   Event = "closed"
)

// ErrTransition is an event that does not apply to the state.
var ErrTransition = errors.New("ownership: invalid transition")

// Next returns the state after e. The result equals s when nothing changes.
// On an error the state stays s.
func Next(s State, e Event) (State, error) {
	if !s.Owner.Valid() {
		return s, fmt.Errorf("%w: unknown owner %q", ErrTransition, s.Owner)
	}
	next := s
	switch e {
	case AIReplied:
		// The AI never answers over a person or in a closed conversation. It
		// gets a person's conversation back only by HandToAI.
		if s.Owner == Human || s.Closed {
			return s, invalid(s, e)
		}
		next.Owner = AI
	case AgentReplied, AssignedUser:
		// Also in a closed conversation: a person may write in it.
		next.Owner = Human
	case Unassigned:
		if s.Owner == Human {
			next.Owner = None
		}
	case HandToAI:
		if s.Closed {
			return s, invalid(s, e)
		}
		next.Owner = AI
	case Reopened:
		// The owner stays: a customer who writes again goes on with whoever
		// answered them.
		next.Closed = false
	case Closed:
		next.Closed = true
	default:
		return s, fmt.Errorf("%w: unknown event %q", ErrTransition, e)
	}
	return next, nil
}

func invalid(s State, e Event) error {
	return fmt.Errorf("%w: %s with owner %s (closed: %t)", ErrTransition, e, s.Owner, s.Closed)
}

// PersonAnswers reports whether the AI stays silent in an open conversation.
// ownerRule is the organization's flag (MCF-15). Without it, or while no
// owner is recorded, the old rule holds: a person is assigned or ever wrote
// to the customer (asked only when needed).
func PersonAnswers(ownerRule, recorded bool, owner Owner, assigned bool, personWrote func() (bool, error)) (bool, error) {
	if ownerRule && recorded {
		return owner == Human, nil
	}
	if assigned {
		return true, nil
	}
	return personWrote()
}
