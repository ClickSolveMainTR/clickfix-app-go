package authz

import (
	"context"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/jackc/pgx/v5/pgtype"
)

// Permissions a custom role is made of (TMS-9). Migration 000260 checks the
// same names. Privacy, archiving, the key and the owner department of a
// project stay with CanManage.
const (
	PermissionView                = "view"
	PermissionEdit                = "edit"
	PermissionCreateProjects      = "create_projects"
	PermissionEditProjectSettings = "edit_project_settings"
	PermissionManageMembers       = "manage_members"
	PermissionManageRoles         = "manage_roles"
)

// permissions lists them in the order screens show them: what a permission
// gives (stored) and what to ask for to know whether somebody has it (asked).
var permissions = []struct{ name, stored, asked string }{
	{PermissionView, Viewer, CanView},
	{PermissionEdit, Editor, CanEdit},
	{PermissionCreateProjects, CanCreateProjects, CanCreateProjects},
	{PermissionEditProjectSettings, CanEditSettings, CanEditSettings},
	{PermissionManageMembers, CanManageMembers, CanManageMembers},
	{PermissionManageRoles, CanManageRoles, CanManageRoles},
}

// Permissions returns the names of all permissions.
func Permissions() []string {
	out := make([]string, 0, len(permissions))
	for _, p := range permissions {
		out = append(out, p.name)
	}
	return out
}

// PermissionRelation returns the relation to ask for a permission, "" for an
// unknown one.
func PermissionRelation(name string) string {
	for _, p := range permissions {
		if p.name == name {
			return p.asked
		}
	}
	return ""
}

// RoleRelation returns the relation that covers a system role: whoever gives
// or takes the role must have it. "" for any other name.
func RoleRelation(role string) string {
	return map[string]string{Viewer: CanView, Editor: CanEdit, Manager: CanManage}[role]
}

// storedRelation turns the permission of a custom role into the relation it
// gives; other relations stay as they are.
func storedRelation(relation string) string {
	for _, p := range permissions {
		if p.name == relation {
			return p.stored
		}
	}
	return relation
}

// Held is what one person has at one moment.
type Held struct{ all reached }

// Has reports whether the person has the relation on the object.
func (h Held) Has(relation string, object Object) bool {
	return slices.Contains(h.all[reachKey(object.Type, relation)], object.ID)
}

// Any reports whether the person has the relation on any object of a type.
func (h Held) Any(relation, objectType string) bool {
	return len(h.all[reachKey(objectType, relation)]) > 0
}

// Holding reads what a person has now, in the caller's transaction.
func Holding(ctx context.Context, q *db.Queries, orgID, userID int64) (Held, error) {
	return holding(ctx, q, orgID, userID, pgtype.Timestamptz{})
}

// HoldingUntil is Holding for what lasts at least until the given time; the
// zero time is for good, as in CheckUntil.
func HoldingUntil(ctx context.Context, q *db.Queries, orgID, userID int64, until time.Time) (Held, error) {
	return holding(ctx, q, orgID, userID, lastsUntil(until))
}

func holding(ctx context.Context, q *db.Queries, orgID, userID int64, limit pgtype.Timestamptz) (Held, error) {
	m, err := parsedModel()
	if err != nil {
		return Held{}, err
	}
	all, err := m.reach(ctx, User(userID), tupleReader(q, orgID, limit))
	return Held{all: all}, err
}
