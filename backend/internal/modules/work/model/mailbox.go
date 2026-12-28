package model

import (
	"errors"

	"github.com/google/uuid"
)

// MailboxResource is the audit resource of the e-mail inboxes (TMS-48).
const MailboxResource = "work.mailboxes"

// Errors of the e-mail inboxes.
var (
	// ErrMailboxNotFound: no such inbox, or it is not one for e-mail.
	ErrMailboxNotFound = errors.New("e-mail inbox not found")
	// ErrMailboxLinked: the inbox belongs to a project the caller does not see.
	ErrMailboxLinked = errors.New("the inbox belongs to another project")
	// ErrMailboxChanged: somebody else was faster.
	ErrMailboxChanged = errors.New("the inbox was changed meanwhile")
)

// Mailbox says where the new conversations of an e-mail inbox go: to a project
// as its requests, to a department, or just to the inbox when both are nil.
type Mailbox struct {
	Project    *ProjectRef    `json:"project"`
	Department *DepartmentRef `json:"department"`
	// Hidden: they go to a project the caller does not see.
	Hidden bool `json:"hidden"`
}

// MailboxInput has at most one of the two; none is just the inbox.
type MailboxInput struct {
	ProjectUUID    *uuid.UUID `json:"project_uuid"`
	DepartmentUUID *uuid.UUID `json:"department_uuid"`
}

// ProjectMailbox is an inbox whose mail becomes requests of the project.
type ProjectMailbox struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
	// Address is the one customers write to.
	Address string `json:"address"`
	Status  string `json:"status"`
}

// MailboxChange is what changed, for the activity log.
type MailboxChange struct {
	Action  string
	Payload map[string]any
}
