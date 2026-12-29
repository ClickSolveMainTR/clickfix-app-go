package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// RequestResource is the activity resource of requests (TMS-46). A request is
// a conversation that belongs to a project, so its uuid is the conversation's.
const RequestResource = "work.requests"

// Request errors.
var (
	// ErrProjectRequestNotFound: no such conversation, one the caller does not see in
	// the inbox, or one that belongs to no project they see.
	ErrProjectRequestNotFound = errors.New("request not found")
	// ErrRequestLinked: the conversation belongs to a project the caller does
	// not see, so they cannot move it.
	ErrRequestLinked = errors.New("the conversation belongs to another project")
	// ErrRequestMerged: the conversation went into another one.
	ErrRequestMerged = errors.New("the conversation was merged into another one")
	// ErrRequestChanged: somebody was faster.
	ErrRequestChanged = errors.New("the request was changed meanwhile; load it again")
)

// NamedRef is a contact or company shown on a request.
type NamedRef struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}

// Request is a conversation of a project.
type Request struct {
	UUID    uuid.UUID `json:"uuid"`
	Number  int64     `json:"number"`
	Subject string    `json:"subject"`
	// Status always fits the state of the conversation, whoever changed that.
	Status             ConfigItem  `json:"status"`
	Category           *ConfigItem `json:"category"`
	ConversationStatus string      `json:"conversation_status"`
	Priority           string      `json:"priority"`
	ChannelType        string      `json:"channel_type"`
	Contact            NamedRef    `json:"contact"`
	Company            *NamedRef   `json:"company"`
	Assignee           *UserRef    `json:"assignee"`
	// Department is where the conversation was routed to; it is changed there.
	Department *DepartmentRef `json:"department"`
	// Tasks counts its tasks (TMS-51), also those the caller does not see.
	Tasks         TaskProgress `json:"tasks"`
	CreatedAt     time.Time    `json:"created_at"`
	LastMessageAt *time.Time   `json:"last_message_at"`
}

// RequestLink says which project a conversation belongs to.
type RequestLink struct {
	Project *ProjectRef `json:"project"`
	Request *Request    `json:"request"`
	// Hidden: it belongs to a project the caller does not see.
	Hidden bool `json:"hidden"`
	// CanEdit: may change the request, move it and take it out of the project;
	// or decide about it while it waits.
	CanEdit bool `json:"can_edit"`
	// Waiting is set while the conversation waits in a project the caller sees.
	Waiting *RequestWaiting `json:"waiting"`
}

// Why mail waits in a project (TMS-50).
const (
	// WaitingUninvited: the project did not invite the address.
	WaitingUninvited = "uninvited"
	// WaitingUnverified: anybody may have written the address (TMS-49).
	WaitingUnverified = "unverified"
)

// RequestWaiting says where a conversation waits to become a request.
type RequestWaiting struct {
	Project ProjectRef `json:"project"`
	Reason  string     `json:"reason"`
}

// WaitingRequest is a mail in the waiting box of a project.
type WaitingRequest struct {
	UUID      uuid.UUID `json:"uuid"`
	Number    int64     `json:"number"`
	Subject   string    `json:"subject"`
	Preview   string    `json:"preview"`
	Contact   NamedRef  `json:"contact"`
	Email     string    `json:"email"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// RequestFilter narrows the requests of a project.
type RequestFilter struct {
	Limit, Offset        int32
	Q                    string
	Statuses, Categories []uuid.UUID
}

// RequestInput opens a request for a customer: a new conversation.
type RequestInput struct {
	ContactUUID  uuid.UUID  `json:"contact_uuid"`
	InboxUUID    uuid.UUID  `json:"inbox_uuid"`
	Subject      string     `json:"subject"`
	CategoryUUID *uuid.UUID `json:"category_uuid"`
}

// RequestLinkInput makes a conversation a request of a project.
type RequestLinkInput struct {
	ProjectUUID  uuid.UUID  `json:"project_uuid"`
	CategoryUUID *uuid.UUID `json:"category_uuid"`
}

// RequestPatch changes a request. A status of another category also changes
// the state of the conversation.
type RequestPatch struct {
	StatusUUID   *uuid.UUID          `json:"status_uuid"`
	CategoryUUID Optional[uuid.UUID] `json:"category_uuid"`
}

// RequestChange tells the handler what to record; nil when nothing changed.
type RequestChange struct {
	Action  string
	Payload map[string]any
}

// Reasons for a suggestion without a category and tags.
const (
	// RequestNoText: neither a subject nor a message to go by.
	RequestNoText = "no_text"
	// RequestNoMatch: nothing fits that the request does not have already.
	RequestNoMatch = "no_match"
)

// RequestTag is a tag of the inbox.
type RequestTag struct {
	UUID  uuid.UUID `json:"uuid"`
	Name  string    `json:"name"`
	Color string    `json:"color"`
}

// RequestSuggestion is what AI proposes for a request (TMS-74); nothing of it
// is applied.
type RequestSuggestion struct {
	Category *ConfigItem  `json:"category"`
	Tags     []RequestTag `json:"tags"`
	// Reason is set when there is neither.
	Reason *string `json:"reason"`
}

// Senders of the messages a customer sees.
const (
	PortalSenderCustomer = "customer"
	PortalSenderSupport  = "support"
)

// PortalProject is a project of a customer. The portal types below name all a
// customer may know; nothing else about the project or the conversation is told.
type PortalProject struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
	// Role is own or all (of their company).
	Role string `json:"role"`
	// Archived: its requests can be answered, but it takes no new ones.
	Archived bool `json:"archived"`
}

// MaxPortalFiles is how many files one message of a customer has.
const MaxPortalFiles = 5

// ErrPortalPaused: the organization paused the portal's inbox.
var ErrPortalPaused = errors.New("the portal takes no new requests at the moment")

// PortalMessageInput is a message a customer sends (TMS-47). Key is a uuid the
// client makes for it: sent again with the same one, it is stored once.
type PortalMessageInput struct {
	Content string
	Key     uuid.UUID
}

// PortalRequestInput opens a request.
type PortalRequestInput struct {
	Subject      string
	CategoryUUID *uuid.UUID
	PortalMessageInput
}

// PortalCategory is what a new request can be about.
type PortalCategory struct {
	UUID uuid.UUID `json:"uuid"`
	PortalLabel
}

// PortalAttachment is a file of a message; its link is asked for separately.
type PortalAttachment struct {
	UUID         uuid.UUID `json:"uuid"`
	Filename     string    `json:"filename"`
	ContentType  string    `json:"content_type"`
	SizeBytes    int64     `json:"size_bytes"`
	HasThumbnail bool      `json:"has_thumbnail"`
}

// PortalLabel is a status or category as customers see it.
type PortalLabel struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// PortalStatus also says whether the request is open, pending or resolved.
type PortalStatus struct {
	PortalLabel
	Category string `json:"category"`
}

// PortalRequest is a request in the portal.
type PortalRequest struct {
	UUID        uuid.UUID    `json:"uuid"`
	Number      int64        `json:"number"`
	Subject     string       `json:"subject"`
	Project     NamedRef     `json:"project"`
	Status      PortalStatus `json:"status"`
	Category    *PortalLabel `json:"category"`
	ContactName string       `json:"contact_name"`
	// Own: the customer opened it themselves.
	Own       bool      `json:"own"`
	CreatedAt time.Time `json:"created_at"`
}

// PortalMessage is a message the customer wrote or received. Replies name
// nobody of the team.
type PortalMessage struct {
	UUID       uuid.UUID  `json:"uuid"`
	Sender     string     `json:"sender"`
	SenderName *string    `json:"sender_name"`
	Content    string     `json:"content"`
	CreatedAt  time.Time  `json:"created_at"`
	EditedAt   *time.Time `json:"edited_at"`
	// Attachments leaves out files that did not pass the scan.
	Attachments []PortalAttachment `json:"attachments"`
}

// PortalMessages is one page, newest first.
type PortalMessages struct {
	Items   []PortalMessage `json:"items"`
	HasMore bool            `json:"has_more"`
}
