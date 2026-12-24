// Package authz answers who may do what inside the work management module
// (TMS-7). Organization roles (tenant.work.access) stay the outer gate; this
// package decides per project, team, department and organization, and roles
// reach down from a scope to what is below it (TMS-8). The default answer is no.
package authz

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
)

// Object and subject types.
const (
	TypeUser         = "user"
	TypeTeam         = "team"
	TypeDepartment   = "department"
	TypeOrganization = "organization"
	TypeProject      = "project"
)

// Relations to ask for with Check and ListObjects.
const (
	CanView   = "can_view"
	CanEdit   = "can_edit"
	CanManage = "can_manage"
)

// Relations to store with Write. A manager can also edit and view, an editor
// can also view.
const (
	Viewer  = "viewer"
	Editor  = "editor"
	Manager = "manager"
)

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

// Tuple says that Subject has Relation on Object.
type Tuple struct {
	Object   Object
	Relation string
	Subject  Subject
}

// Checker answers access questions of one organization. The subject is one
// person, such as User(id); a subject with a Relation is ErrInvalid. On an
// error the answer is no.
type Checker interface {
	// Check reports whether the subject has the relation on the object.
	Check(ctx context.Context, orgID int64, subject Subject, relation string, object Object) (bool, error)
	// ListObjects returns the ids of every object of the type the subject has
	// the relation on, in ascending order. An empty list means none.
	ListObjects(ctx context.Context, orgID int64, subject Subject, relation, objectType string) ([]int64, error)
}

// Writer stores and removes tuples in the caller's transaction (q comes from
// Queries.WithTx).
//
// It does not check whether the acting user may give this access: callers ask
// Checker for CanManage first. The caller also writes the audit record and the
// outbox event of the change it makes.
type Writer interface {
	// Write removes and then adds tuples. Adding an existing tuple or removing
	// a missing one is not an error.
	Write(ctx context.Context, q *db.Queries, orgID int64, add, remove []Tuple) error
	// DeleteObject removes every tuple of a deleted object.
	DeleteObject(ctx context.Context, q *db.Queries, orgID int64, object Object) error
}
