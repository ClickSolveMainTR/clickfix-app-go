package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Comment errors (TMS-24).
var (
	ErrCommentNotFound = errors.New("comment not found")
	// ErrCommentForbidden: only the author edits a comment; only the author or
	// a manager of the project deletes it.
	ErrCommentForbidden = errors.New("not allowed to change this comment")
)

// Comment is a comment on a task.
type Comment struct {
	UUID uuid.UUID `json:"uuid"`
	// Body is Markdown. A mention is written as the name of the person;
	// Mentions tells who is meant.
	Body string `json:"body"`
	// Author is null when the account is gone.
	Author   *UserRef  `json:"author"`
	Mentions []UserRef `json:"mentions"`
	// EditedAt is when the text was last changed, null when it never was.
	EditedAt  *time.Time `json:"edited_at"`
	CreatedAt time.Time  `json:"created_at"`
	CanEdit   bool       `json:"can_edit"`
	CanDelete bool       `json:"can_delete"`
}

// CommentEdit is an earlier text of a comment.
type CommentEdit struct {
	PreviousBody string    `json:"previous_body"`
	EditedAt     time.Time `json:"edited_at"`
}

// CommentInput writes or changes a comment; fields left out stay as they are.
type CommentInput struct {
	Body         *string      `json:"body"`
	MentionUUIDs *[]uuid.UUID `json:"mention_uuids"`
}
