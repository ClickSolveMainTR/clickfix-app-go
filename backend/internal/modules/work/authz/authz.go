// Package authz answers who may do what inside the work management module
// (TMS-7). Organization roles (tenant.work.access) stay the outer gate; this
// package decides per project, team, department and organization, and roles
// reach down from a scope to what is below it (TMS-8). The default answer is no.
package authz

import (
	"context"
	"errors"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
)

// Object and subject types.
const (
	TypeUser         = "user"
	TypeTeam         = "team"
	TypeDepartment   = "department"
	TypeOrganization = "organization"
	TypeProject      = "project"
	// TypeTask knows only CanView, for tasks dispatched to a department of the
	// person (TMS-61).
	TypeTask = "task"
)

// Relations to ask for with Check and ListObjects.
const (
	CanView   = "can_view"
	CanEdit   = "can_edit"
	CanManage = "can_manage"
)

// Parts of CanManage that a custom role can give alone (TMS-9). Projects know
// only CanEditSettings and CanManageMembers.
const (
	CanCreateProjects = "can_create_projects"
	CanEditSettings   = "can_edit_settings"
	CanManageMembers  = "can_manage_members"
	CanManageRoles    = "can_manage_roles"
)

// Relations to store with Write. A manager can also edit and view, an editor
// can also view.
const (
	Viewer  = "viewer"
	Editor  = "editor"
	Manager = "manager"
)

// Custom is the relation of a tuple that gives the custom role Tuple.Role.
const Custom = "custom"

// Member is the subject relation that names the members of a team or
// department: Subject{Type: TypeTeam, ID: id, Relation: Member}.
const Member = "member"

// owner is the relation of the organization's owners to it.
const owner = "owner"

// Parent links a project to its owner department, whose roles reach the
// project: {Object: project, Relation: Parent, Subject: {Type: TypeDepartment, ID: id}}.
// Write it with the project and replace it when the owner changes.
const Parent = "parent"

// ErrInvalid is a type, relation or subject the model does not allow. It is a
// programming error, not a denial.
var ErrInvalid = errors.New("authz: invalid relation")

// Object is a record access is decided on, by internal id.
type Object struct {
	Type string
	ID   int64
}

// Subject is who a tuple gives access to: a user (Relation empty) or the
// members of a team or department (Relation Member). What owners and members
// of the organization get on projects is derived, so Write refuses the
// organization as subject.
type Subject struct {
	Type     string
	ID       int64
	Relation string
}

// User is the subject for one user.
func User(id int64) Subject { return Subject{Type: TypeUser, ID: id} }

// Tuple says that Subject has Relation on Object. Role is the internal id of a
// custom role and goes with the relation Custom.
type Tuple struct {
	Object   Object
	Relation string
	Subject  Subject
	Role     int64
}

// Window is when a stored role counts: from StartsAt until ExpiresAt. The zero
// Window is permanent (TMS-12).
type Window struct{ StartsAt, ExpiresAt time.Time }

// Permanent reports whether the window has no end.
func (w Window) Permanent() bool { return w == Window{} }

// Checker answers access questions of one organization. The subject is one
// person, such as User(id); a subject with a Relation is ErrInvalid. On an
// error the answer is no.
type Checker interface {
	// Check reports whether the subject has the relation on the object.
	Check(ctx context.Context, orgID int64, subject Subject, relation string, object Object) (bool, error)
	// CheckUntil is Check for access that lasts at least until the given time;
	// the zero time asks for permanent access. Ask it before giving access, so
	// that nobody gives more time than they have.
	CheckUntil(ctx context.Context, orgID int64, subject Subject, relation string, object Object, until time.Time) (bool, error)
	// ListObjects returns the ids of every object of the type the subject has
	// the relation on, in ascending order. An empty list means none.
	ListObjects(ctx context.Context, orgID int64, subject Subject, relation, objectType string) ([]int64, error)
}

// Writer stores and removes tuples in the caller's transaction (q comes from
// Queries.WithTx).
//
// It does not check whether the acting user may give this access: callers ask
// Checker.CheckUntil for CanManage first. The caller also writes the audit record and the
// outbox event of the change it makes.
type Writer interface {
	// Write removes and then adds permanent tuples. Adding an existing tuple or
	// removing a missing one is not an error.
	Write(ctx context.Context, q *db.Queries, orgID int64, add, remove []Tuple) error
	// Grant stores one role with a window. A temporary role takes the new
	// window or becomes permanent; a permanent one stays as it is, and the
	// answer is false.
	Grant(ctx context.Context, q *db.Queries, orgID int64, t Tuple, w Window) (bool, error)
	// DeleteObject removes every tuple of a deleted object.
	DeleteObject(ctx context.Context, q *db.Queries, orgID int64, object Object) error
}
