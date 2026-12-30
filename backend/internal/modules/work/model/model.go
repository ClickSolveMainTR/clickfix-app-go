// Package model defines the domain types for the work management module.
package model

import "github.com/google/uuid"

// Feature is the billing_features key that enables the work module per organization.
const Feature = "work"

// Overview is the overview payload returned by GET /v1/work for the current organization.
type Overview struct {
	OrganizationUUID uuid.UUID `json:"organization_uuid"`
	OrganizationSlug string    `json:"organization_slug"`
	Module           string    `json:"module"`
	Enabled          bool      `json:"enabled"`
	// CanCreateProjects: the caller may open a project in some department.
	CanCreateProjects bool `json:"can_create_projects"`
	// CanManageRoles: the caller manages the roles of some scope.
	CanManageRoles bool `json:"can_manage_roles"`
	// NeedsDepartment: the organization has no department yet, so nobody can
	// open a project until one is created (CF-291).
	NeedsDepartment bool `json:"needs_department"`
}
