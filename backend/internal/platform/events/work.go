package events

import "github.com/google/uuid"

// Work management (TMS) domain events.
const (
	WorkTaskCreated    = "work.task.created"
	WorkTaskUpdated    = "work.task.updated"
	WorkRequestCreated = "work.request.created"
)

// WorkPayload: work.task.* and work.request.*. ChangedFields carries only
// field names, never values.
type WorkPayload struct {
	EntityUUID    uuid.UUID `json:"entity_uuid"`
	ChangedFields []string  `json:"changed_fields,omitempty"`
}
