package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	// draftTokenTTL is only for connecting; the page asks for a new token
	// each time it connects.
	draftTokenTTL = time.Minute
	draftAudience = "collab"
	draftTask     = "task"
)

// Drafts is the use case of texts several people write together (TMS-37). The
// collab service carries the text between them and asks here who may take part.
// Saving to the task is the ordinary update of the task.
type Drafts struct {
	tasks    *Tasks
	work     *Service
	resolver orgctx.Resolver
	cfg      config.CollabConfig
}

// NewDrafts builds the use case.
func NewDrafts(tasks *Tasks, work *Service, resolver orgctx.Resolver, cfg config.CollabConfig) *Drafts {
	return &Drafts{tasks: tasks, work: work, resolver: resolver, cfg: cfg}
}

// Open starts a session for somebody who may edit the description.
func (s *Drafts) Open(ctx context.Context, org orgctx.Scope, user int64, person, task uuid.UUID) (model.DraftSession, error) {
	if _, err := s.editable(ctx, org.ID, user, task); err != nil {
		return model.DraftSession{}, err
	}
	if !s.cfg.Enabled() {
		return model.DraftSession{}, nil
	}
	exp := time.Now().UTC().Add(draftTokenTTL)
	document := strings.Join([]string{draftTask, org.UUID.String(), task.String()}, ":")
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"aud": draftAudience, "sub": person.String(), "document": document, "exp": exp.Unix(),
	}).SignedString([]byte(s.cfg.Secret))
	if err != nil {
		return model.DraftSession{}, fmt.Errorf("sign draft token: %w", err)
	}
	return model.DraftSession{Enabled: true, URL: s.cfg.WSURL, Document: document, Token: token, ExpiresAt: &exp}, nil
}

// Authorize lets the holder of a token into the document. The rights are those
// of now, not of when the token was made.
func (s *Drafts) Authorize(ctx context.Context, document, token string) (model.DraftPerson, error) {
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return []byte(s.cfg.Secret), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithAudience(draftAudience), jwt.WithExpirationRequired())
	if err != nil || claims["document"] != document {
		return model.DraftPerson{}, model.ErrDraftDenied
	}
	sub, _ := claims["sub"].(string)
	person, err := uuid.Parse(sub)
	if err != nil {
		return model.DraftPerson{}, model.ErrDraftDenied
	}
	u, err := s.allowed(ctx, document, person)
	if err != nil {
		return model.DraftPerson{}, err
	}
	return model.DraftPerson{UUID: u.Uuid, Name: strings.TrimSpace(u.Name + " " + u.Surname)}, nil
}

// StillAllowed returns those of the people who may still edit the document.
func (s *Drafts) StillAllowed(ctx context.Context, document string, people []uuid.UUID) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(people))
	for _, person := range people {
		_, err := s.allowed(ctx, document, person)
		if errors.Is(err, model.ErrDraftDenied) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, person)
	}
	return out, nil
}

// Load returns the stored draft, nil when there is none.
func (s *Drafts) Load(ctx context.Context, document string) ([]byte, error) {
	t, err := s.find(ctx, document)
	if err != nil {
		return nil, err
	}
	state, err := s.tasks.projects.q.GetWorkTaskDraft(ctx, db.GetWorkTaskDraftParams{OrganizationID: t.OrganizationID, TaskID: t.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return state, err
}

// Store keeps the draft. It is not a change of the task: no event, no audit.
func (s *Drafts) Store(ctx context.Context, document string, state []byte) error {
	if len(state) > model.MaxDraftBytes {
		return model.ErrDraftTooLarge
	}
	t, err := s.find(ctx, document)
	if err != nil {
		return err
	}
	n, err := s.tasks.projects.q.SaveWorkTaskDraft(ctx, db.SaveWorkTaskDraftParams{OrganizationID: t.OrganizationID, TaskID: t.ID, State: state})
	if err == nil && n == 0 {
		err = model.ErrTaskNotFound
	}
	return err
}

// editable returns the task when the user may change its description now.
func (s *Drafts) editable(ctx context.Context, org, user int64, task uuid.UUID) (db.WorkTask, error) {
	t, access, err := s.tasks.open(ctx, org, user, task)
	if err != nil {
		return t, err
	}
	text := ""
	if !access.mayChange(model.TaskInput{Description: &text}) {
		return t, model.ErrTaskForbidden
	}
	p, err := s.tasks.projects.q.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: t.ProjectID})
	if err == nil && p.ArchivedAt.Valid {
		err = model.ErrArchived
	}
	return t, err
}

// allowed is what the routes of the module check, for a person without a
// request of their own: member, permission, module and the right to edit.
func (s *Drafts) allowed(ctx context.Context, document string, person uuid.UUID) (db.User, error) {
	org, task, ok := parseDraft(document)
	if !ok {
		return db.User{}, model.ErrDraftDenied
	}
	u, err := s.tasks.projects.q.GetUserByUUID(ctx, person)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && u.Status != "active" {
		return u, model.ErrDraftDenied
	}
	if err != nil {
		return u, err
	}
	scope, err := s.resolver.Resolve(ctx, org.String(), u.ID)
	switch {
	case errors.Is(err, orgctx.ErrOrganizationNotFound), errors.Is(err, orgctx.ErrNotMember), errors.Is(err, orgctx.ErrSuspended), errors.Is(err, orgctx.ErrAccessExpired):
		return u, model.ErrDraftDenied
	case err != nil:
		return u, err
	case !scope.Has(rbac.PermTenantWorkAccess):
		return u, model.ErrDraftDenied
	}
	err = s.work.Gate(ctx, scope.ID)
	if err == nil {
		_, err = s.editable(ctx, scope.ID, u.ID, task)
	}
	if errors.Is(err, entitlement.ErrDenied) || errors.Is(err, model.ErrTaskNotFound) || errors.Is(err, model.ErrTaskForbidden) || errors.Is(err, model.ErrArchived) {
		err = model.ErrDraftDenied
	}
	return u, err
}

// find returns the task of a document.
func (s *Drafts) find(ctx context.Context, document string) (db.WorkTask, error) {
	org, task, ok := parseDraft(document)
	if !ok {
		return db.WorkTask{}, model.ErrTaskNotFound
	}
	o, err := s.tasks.projects.q.GetOrganizationByUUID(ctx, org)
	if err == nil {
		var t db.WorkTask
		if t, err = s.tasks.projects.q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: o.ID, Uuid: task}); err == nil {
			return t, nil
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrTaskNotFound
	}
	return db.WorkTask{}, err
}

func parseDraft(document string) (org, task uuid.UUID, ok bool) {
	parts := strings.Split(document, ":")
	if len(parts) != 3 || parts[0] != draftTask {
		return org, task, false
	}
	org, orgErr := uuid.Parse(parts[1])
	task, taskErr := uuid.Parse(parts[2])
	return org, task, orgErr == nil && taskErr == nil
}
