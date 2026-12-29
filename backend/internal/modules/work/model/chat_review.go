package model

import (
	"errors"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/chatfiles"
	"github.com/google/uuid"
)

// ChatReviewResource is the audit resource of chat reviews (TMS-64).
const ChatReviewResource = "work.chat_reviews"

// Chat review errors.
var (
	ErrChatReviewNotFound = errors.New("chat review not found")
	// ErrChatReviewForbidden: somebody decides on their own request, or acts
	// in the name of another person.
	ErrChatReviewForbidden = errors.New("a chat review is asked for and decided by two different members, each in their own session")
	ErrChatReviewPending   = errors.New("you already have a pending request for this channel")
	ErrChatReviewDecided   = errors.New("the request is not pending any more")
	// ErrChatReviewClosed: not approved, ended, or the project of the channel
	// is private now.
	ErrChatReviewClosed     = errors.New("the chat review is not open")
	ErrChatReviewNoApprover = errors.New("nobody else in the organization may approve a chat review")
)

// ChatReviewInput asks to read a channel. A to in the future means now, and
// without duration_hours the access lasts a day from the approval.
type ChatReviewInput struct {
	ChannelUUID   uuid.UUID `json:"channel_uuid"`
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
	Reason        string    `json:"reason"`
	DurationHours *int      `json:"duration_hours"`
}

// ChatReviewRejection rejects a request; the person who asked reads the reason.
type ChatReviewRejection struct {
	Reason string `json:"reason"`
}

// ChatReviewFilter narrows the list.
type ChatReviewFilter struct {
	Limit, Offset int32
	// ToDecide lists the reviews of everybody else instead of the caller's.
	ToDecide bool
	Status   string
}

// ChatReviewChannel is a channel that can be reviewed.
type ChatReviewChannel struct {
	UUID  uuid.UUID `json:"uuid"`
	Title string    `json:"title"`
	// Scope is department, team or project.
	Scope string `json:"scope"`
}

// ChatReview is a request to read a channel, and the access it gave.
type ChatReview struct {
	UUID        uuid.UUID `json:"uuid"`
	ChannelUUID uuid.UUID `json:"channel_uuid"`
	// Channel is null when its project has become private.
	Channel       *ChatReviewChannel `json:"channel"`
	User          UserRef            `json:"user"`
	From          time.Time          `json:"from"`
	To            time.Time          `json:"to"`
	DurationHours int32              `json:"duration_hours"`
	Reason        string             `json:"reason"`
	Status        string             `json:"status"`
	// Open is whether the person who asked can read the channel now.
	Open      bool       `json:"open"`
	CreatedAt time.Time  `json:"created_at"`
	DecidedAt *time.Time `json:"decided_at"`
	DecidedBy *UserRef   `json:"decided_by"`
	// DecisionReason is set on a rejected request.
	DecisionReason *string    `json:"decision_reason"`
	ExpiresAt      *time.Time `json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at"`
}

// ChatReviewMessage is a message as a review shows it.
type ChatReviewMessage struct {
	UUID uuid.UUID `json:"uuid"`
	// ParentUUID is the message this one answers; it may be outside the range.
	ParentUUID *uuid.UUID       `json:"parent_uuid"`
	Sender     UserRef          `json:"sender"`
	Body       string           `json:"body"`
	IsAI       bool             `json:"is_ai"`
	CreatedAt  time.Time        `json:"created_at"`
	EditedAt   *time.Time       `json:"edited_at"`
	DeletedAt  *time.Time       `json:"deleted_at"`
	Files      []chatfiles.File `json:"files"`
}
