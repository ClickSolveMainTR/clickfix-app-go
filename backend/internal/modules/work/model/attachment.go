package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrAttachmentNotFound means the task has no such file.
	ErrAttachmentNotFound = errors.New("attachment not found")
	// ErrAttachmentForbidden means the caller neither uploaded the file nor
	// manages the project.
	ErrAttachmentForbidden = errors.New("not allowed to delete this attachment")
	// ErrQuarantined means the file did not pass the security scan.
	ErrQuarantined = errors.New("the file is in quarantine")
)

// TaskAttachment is a file of a task (TMS-25).
type TaskAttachment struct {
	UUID         uuid.UUID `json:"uuid"`
	Filename     string    `json:"filename"`
	ContentType  string    `json:"content_type"`
	SizeBytes    int64     `json:"size_bytes"`
	HasThumbnail bool      `json:"has_thumbnail"`
	// Quarantined files did not pass the security scan and cannot be read.
	Quarantined bool `json:"quarantined"`
	// Uploader is null when the account is gone.
	Uploader  *UserRef  `json:"uploader"`
	CreatedAt time.Time `json:"created_at"`
	CanDelete bool      `json:"can_delete"`
}
