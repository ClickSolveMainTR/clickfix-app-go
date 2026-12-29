package model

import (
	"time"

	"github.com/google/uuid"
)

// Tree is the department tree (TMS-4) as two flat lists. Teams come with
// parents before their sub-teams; a team without a department is included.
type Tree struct {
	Departments []TreeDepartment `json:"departments"`
	Teams       []TreeTeam       `json:"teams"`
}

// TreeDepartment is a department of the tree.
type TreeDepartment struct {
	UUID      uuid.UUID `json:"uuid"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	SortOrder int32     `json:"sort_order"`
	// MemberCount counts direct members only, not the members of its teams.
	MemberCount int64 `json:"member_count"`
}

// TreeTeam is a team of the tree; Depth is 0 at the top level.
type TreeTeam struct {
	UUID           uuid.UUID  `json:"uuid"`
	Name           string     `json:"name"`
	Color          string     `json:"color"`
	DepartmentUUID *uuid.UUID `json:"department_uuid"`
	ParentUUID     *uuid.UUID `json:"parent_uuid"`
	Depth          int32      `json:"depth"`
	// MemberCount counts the team's own members, not those of its sub-teams.
	MemberCount int64 `json:"member_count"`
}

// Member is a direct member of a department.
type Member struct {
	UUID     uuid.UUID `json:"uuid"`
	Email    string    `json:"email"`
	Name     string    `json:"name"`
	Surname  string    `json:"surname"`
	Status   string    `json:"status"`
	JoinedAt time.Time `json:"joined_at"`
}

// Memberships are the departments and teams a person is directly in.
type Memberships struct {
	Departments []Ref            `json:"departments"`
	Teams       []TeamMembership `json:"teams"`
}

// TeamMembership is a team of a person with the role in it.
type TeamMembership struct {
	UUID           uuid.UUID  `json:"uuid"`
	Name           string     `json:"name"`
	Color          string     `json:"color"`
	Role           string     `json:"role"`
	DepartmentUUID *uuid.UUID `json:"department_uuid"`
	ParentUUID     *uuid.UUID `json:"parent_uuid"`
}
