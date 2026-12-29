package model

import (
	"time"

	"github.com/google/uuid"
)

// TaskActivity is one thing that happened to a task (TMS-29).
type TaskActivity struct {
	UUID uuid.UUID `json:"uuid"`
	// Action is created, updated, comment_added and so on: the action of the
	// audit log without its resource.
	Action string `json:"action"`
	// ChangedFields are the names of the fields of an update, never values.
	ChangedFields []string `json:"changed_fields"`
	// Automated: a rule did it with the rights of the actor (TMS-28).
	Automated bool `json:"automated"`
	// Actor is null for the system and when the account is gone.
	Actor     *UserRef  `json:"actor"`
	CreatedAt time.Time `json:"created_at"`
}
