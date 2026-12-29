package model

import "github.com/google/uuid"

// SLAPolicyRef names an SLA policy of the organization.
type SLAPolicyRef struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}

// ProjectSLAPolicy is the policy a project chose.
type ProjectSLAPolicy struct {
	SLAPolicyRef
	// IsActive is false for a policy that is switched off: it does not count.
	IsActive bool `json:"is_active"`
}

// ProjectSLA is the SLA policy of the requests of a project (TMS-52).
type ProjectSLA struct {
	Policy *ProjectSLAPolicy `json:"policy"`
	// HasHours is false when neither the policy nor the organization has
	// working hours: the time then also runs at night and on holidays.
	HasHours bool `json:"has_hours"`
	// Options are the policies to choose from; empty for who may not choose.
	Options []SLAPolicyRef `json:"options"`
}

// ProjectSLAInput sets the policy; null takes it away.
type ProjectSLAInput struct {
	PolicyUUID *uuid.UUID `json:"policy_uuid"`
}
