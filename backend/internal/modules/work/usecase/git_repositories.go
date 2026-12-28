package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/gitdriver"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/crypto"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Git links projects to git repositories (TMS-54). Managing the links needs
// can_edit_settings on the project.
type Git struct {
	projects *Projects
	module   *Service
	box      *crypto.SecretBox
}

// NewGit builds the use case. Without box nothing can be linked or received.
func NewGit(projects *Projects, module *Service, box *crypto.SecretBox) *Git {
	return &Git{projects: projects, module: module, box: box}
}

// List returns the repositories of the project.
func (s *Git) List(ctx context.Context, org, user int64, project uuid.UUID) ([]model.GitRepository, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return nil, err
	}
	rows, err := s.projects.q.ListWorkGitRepositories(ctx, db.ListWorkGitRepositoriesParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]model.GitRepository, 0, len(rows))
	for _, r := range rows {
		out = append(out, toGitRepository(r))
	}
	return out, nil
}

// Link adds a repository and returns the secret its webhook must use.
func (s *Git) Link(ctx context.Context, org, user int64, project uuid.UUID, in model.GitRepositoryInput) (model.LinkedGitRepository, error) {
	var out model.LinkedGitRepository
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return out, err
	}
	name, err := gitdriver.Drivers[gitdriver.ProviderGitHub].Repository(in.Repository)
	if err != nil {
		return out, invalid("repository", "invalid", "owner/name or the address of a GitHub repository")
	}
	if s.box == nil {
		return out, model.ErrGitUnavailable
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return out, fmt.Errorf("webhook secret: %w", err)
	}
	secret := hex.EncodeToString(raw)
	sealed, err := s.box.Encrypt(secret)
	if err != nil {
		return out, err
	}
	var row db.WorkGitRepository
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "repository_linked", p.Uuid, map[string]any{"repository_uuid": row.Uuid.String(), "repository": row.Repository})}
	}
	err = s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, cur db.WorkProject) (string, []string, error) {
		row, err = q.CreateWorkGitRepository(ctx, db.CreateWorkGitRepositoryParams{OrganizationID: org, ProjectID: p.ID, Provider: gitdriver.ProviderGitHub, Repository: name, WebhookSecretEnc: sealed})
		if err != nil {
			return "", nil, mapDBError(err)
		}
		if err := s.addGitRules(ctx, q, org, user, cur); err != nil {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{"repositories"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID})
	})
	if err != nil {
		return out, err
	}
	return model.LinkedGitRepository{GitRepository: toGitRepository(row), WebhookSecret: secret}, nil
}

// Unlink removes the link; its webhook is refused from then on.
func (s *Git) Unlink(ctx context.Context, org, user int64, project, link uuid.UUID) error {
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return err
	}
	var row db.WorkGitRepository
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "repository_unlinked", p.Uuid, map[string]any{"repository_uuid": link.String(), "repository": row.Repository})}
	}
	return s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		row, err = q.DeleteWorkGitRepository(ctx, db.DeleteWorkGitRepositoryParams{OrganizationID: org, ProjectID: p.ID, Uuid: link})
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, model.ErrGitRepositoryNotFound
		}
		if err != nil {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{"repositories"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID})
	})
}

// Receive takes a delivery of the webhook of a link. An unknown link and a
// wrong signature answer alike, so the address tells nothing.
func (s *Git) Receive(ctx context.Context, link uuid.UUID, header http.Header, body []byte) error {
	row, err := s.projects.q.GetWorkGitRepositoryForWebhook(ctx, link)
	if errors.Is(err, pgx.ErrNoRows) {
		return gitdriver.ErrSignature
	}
	if err != nil {
		return err
	}
	driver, ok := gitdriver.Drivers[row.Provider]
	if !ok || s.box == nil {
		return model.ErrGitUnavailable
	}
	secret, err := s.box.Decrypt(row.WebhookSecretEnc)
	if err != nil {
		return err
	}
	event, err := driver.Receive(secret, header, body)
	if err != nil {
		return err
	}
	if err := s.module.Gate(ctx, row.OrganizationID); err != nil {
		return err
	}
	if !strings.EqualFold(event.Repository, row.Repository) {
		return invalid("repository", "mismatch", "the delivery is of another repository")
	}
	if err := s.record(ctx, row, event.Refs); err != nil {
		return err
	}
	return s.projects.q.TouchWorkGitDelivery(ctx, db.TouchWorkGitDeliveryParams{OrganizationID: row.OrganizationID, ID: row.ID})
}

func toGitRepository(r db.WorkGitRepository) model.GitRepository {
	out := model.GitRepository{UUID: r.Uuid, Provider: r.Provider, Repository: r.Repository, CreatedAt: r.CreatedAt.Time}
	if r.LastDeliveryAt.Valid {
		out.LastDeliveryAt = &r.LastDeliveryAt.Time
	}
	return out
}
