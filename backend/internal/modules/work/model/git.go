package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrGitRepositoryNotFound: no such link on the project.
	ErrGitRepositoryNotFound = errors.New("repository link not found")
	// ErrGitRepositoryTaken: the project already has the repository.
	ErrGitRepositoryTaken = errors.New("the project already has this repository")
	// ErrGitUnavailable: the server cannot keep secrets (no encryption key).
	ErrGitUnavailable = errors.New("repository links are not available on this server")
)

// GitRepository is a repository linked to a project (TMS-54).
type GitRepository struct {
	UUID       uuid.UUID `json:"uuid"`
	Provider   string    `json:"provider"`
	Repository string    `json:"repository"`
	// LastDeliveryAt is the last delivery with a valid signature.
	LastDeliveryAt *time.Time `json:"last_delivery_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// LinkedGitRepository is the answer to linking: the only time the webhook
// secret is shown.
type LinkedGitRepository struct {
	GitRepository
	WebhookSecret string `json:"webhook_secret"`
}

// GitRepositoryInput links a repository.
type GitRepositoryInput struct {
	Repository string `json:"repository"`
}
