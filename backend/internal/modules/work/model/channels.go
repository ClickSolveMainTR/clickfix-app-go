package model

import (
	"errors"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/chatfiles"
	"github.com/google/uuid"
)

// ChannelResource is the activity resource name for work channels (TMS-39).
const ChannelResource = "work.channels"

// Channel errors. Non-members receive ErrChannelNotFound so channel existence
// is never revealed.
var (
	ErrChannelNotFound  = errors.New("channel not found")
	ErrMessageNotFound  = errors.New("message not found")
	ErrChannelClosed    = errors.New("channel is closed")
	ErrMessageForbidden = errors.New("you can only modify your own messages")
	ErrMessageConflict  = errors.New("message conflicts with existing client_id")
)

// Channel is a work management chat channel for a department, team, or project.
type Channel struct {
	UUID      uuid.UUID `json:"uuid"`
	Scope     string    `json:"scope"`
	ScopeUUID uuid.UUID `json:"scope_uuid"`
	ScopeName string    `json:"scope_name"`
	Title     string    `json:"title"`
	Unread    int64     `json:"unread"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// OpenChannelInput opens (or returns) the channel for a work scope.
type OpenChannelInput struct {
	Scope string    `json:"scope"`
	UUID  uuid.UUID `json:"uuid"`
}

// ChannelMessage is one message in a work channel.
type ChannelMessage struct {
	UUID       uuid.UUID  `json:"uuid"`
	Body       string     `json:"body"`
	SenderUUID uuid.UUID  `json:"sender_uuid"`
	ClientID   uuid.UUID  `json:"client_id"`
	IsAI       bool       `json:"is_ai"`
	CreatedAt  time.Time  `json:"created_at"`
	EditedAt   *time.Time `json:"edited_at"`
	// ReplyCount and Deleted are set in the main stream only (TMS-40): a
	// deleted message stays there while it has replies.
	Files      []chatfiles.File `json:"files,omitempty"`
	ReplyCount int64            `json:"reply_count"`
	Deleted    bool             `json:"deleted"`
}

// PostChannelMessageInput posts a new message to a work channel.
type PostChannelMessageInput struct {
	Body     string    `json:"body"`
	ClientID uuid.UUID `json:"client_id"`
	// ParentUUID makes the message a reply in that message's thread.
	ParentUUID *uuid.UUID `json:"parent_uuid"`
}

// EditChannelMessageInput updates the body of an existing message.
type EditChannelMessageInput struct {
	Body string `json:"body"`
}

// AvailableChannelScope is a department, team, or project that has no channel yet.
type AvailableChannelScope struct {
	Scope string    `json:"scope"`
	UUID  uuid.UUID `json:"uuid"`
	Name  string    `json:"name"`
}
