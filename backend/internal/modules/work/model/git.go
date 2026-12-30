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
	// ErrGitRepositoryNotLinked: a branch or pull request of a repository the
	// project has no link to (CF-294).
	ErrGitRepositoryNotLinked = errors.New("the repository is not linked to the project")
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

// TaskGitLink is a branch, commit or pull request that names a task (TMS-55).
type TaskGitLink struct {
	Kind       string    `json:"kind"`
	ExternalID string    `json:"external_id"`
	Title      string    `json:"title"`
	URL        string    `json:"url"`
	State      string    `json:"state"`
	Repository string    `json:"repository"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// TaskGitLinkInput is a branch or pull request someone opened for a task
// (CF-294): its GitHub address and, if wanted, a title.
type TaskGitLinkInput struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

// GitRepositoryInput links a repository.
type GitRepositoryInput struct {
	Repository string `json:"repository"`
}
