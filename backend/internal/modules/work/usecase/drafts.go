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
	draftPage     = "page"
)

// Drafts is the use case of texts several people write together: descriptions
// of tasks (TMS-37) and wiki pages (TMS-38). The
// collab service carries the text between them and asks here who may take part.
// Saving is the ordinary update of the task or page.
type Drafts struct {
	tasks    *Tasks
	pages    *Pages
	work     *Service
	resolver orgctx.Resolver
	cfg      config.CollabConfig
}

// NewDrafts builds the use case.
func NewDrafts(tasks *Tasks, work *Service, resolver orgctx.Resolver, cfg config.CollabConfig) *Drafts {
	return &Drafts{tasks: tasks, pages: NewPages(tasks.projects), work: work, resolver: resolver, cfg: cfg}
}

// Open starts a session for somebody who may edit the description.
func (s *Drafts) Open(ctx context.Context, org orgctx.Scope, user int64, person, task uuid.UUID) (model.DraftSession, error) {
	if _, err := s.editable(ctx, org.ID, user, task); err != nil {
		return model.DraftSession{}, err
	}
	return s.session(org, person, draftTask, task)
}

// OpenPage is Open for the text of a page. A personal note is written alone.
func (s *Drafts) OpenPage(ctx context.Context, org orgctx.Scope, user int64, person, page uuid.UUID) (model.DraftSession, error) {
	p, _, err := s.pages.editable(ctx, org.ID, user, page)
	if err != nil || p.OwnerUserID.Valid {
		return model.DraftSession{}, err
	}
	return s.session(org, person, draftPage, page)
}

func (s *Drafts) session(org orgctx.Scope, person uuid.UUID, kind string, id uuid.UUID) (model.DraftSession, error) {
	if !s.cfg.Enabled() {
		return model.DraftSession{}, nil
	}
	exp := time.Now().UTC().Add(draftTokenTTL)
	document := strings.Join([]string{kind, org.UUID.String(), id.String()}, ":")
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
	q := s.tasks.projects.q
	var state []byte
	if t.kind == draftPage {
		state, err = q.GetWorkPageDraft(ctx, db.GetWorkPageDraftParams{OrganizationID: t.org, PageID: t.id})
	} else {
		state, err = q.GetWorkTaskDraft(ctx, db.GetWorkTaskDraftParams{OrganizationID: t.org, TaskID: t.id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return state, err
}

// Store keeps the draft. It is not a change of the task or page: no event, no audit.
func (s *Drafts) Store(ctx context.Context, document string, state []byte) error {
	if len(state) > model.MaxDraftBytes {
		return model.ErrDraftTooLarge
	}
	t, err := s.find(ctx, document)
	if err != nil {
		return err
	}
	q := s.tasks.projects.q
	var n int64
	if t.kind == draftPage {
		n, err = q.SaveWorkPageDraft(ctx, db.SaveWorkPageDraftParams{OrganizationID: t.org, PageID: t.id, State: state})
	} else {
		n, err = q.SaveWorkTaskDraft(ctx, db.SaveWorkTaskDraftParams{OrganizationID: t.org, TaskID: t.id, State: state})
	}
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
	kind, org, id, ok := parseDraft(document)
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
	switch {
	case err != nil:
	case kind == draftPage:
		var p db.WorkPage
		if p, _, err = s.pages.editable(ctx, scope.ID, u.ID, id); err == nil && p.OwnerUserID.Valid {
			err = model.ErrDraftDenied
		}
	default:
		_, err = s.editable(ctx, scope.ID, u.ID, id)
	}
	if errors.Is(err, entitlement.ErrDenied) || errors.Is(err, model.ErrTaskNotFound) || errors.Is(err, model.ErrTaskForbidden) ||
		errors.Is(err, model.ErrPageNotFound) || errors.Is(err, model.ErrPageForbidden) || errors.Is(err, model.ErrArchived) {
		err = model.ErrDraftDenied
	}
	return u, err
}

// draftTarget is the task or page of a document.
type draftTarget struct {
	kind    string
	org, id int64
}

// find returns what a document is the text of.
func (s *Drafts) find(ctx context.Context, document string) (draftTarget, error) {
	kind, org, id, ok := parseDraft(document)
	if !ok {
		return draftTarget{}, model.ErrTaskNotFound
	}
	q := s.tasks.projects.q
	o, err := q.GetOrganizationByUUID(ctx, org)
	out := draftTarget{kind: kind, org: o.ID}
	switch {
	case err != nil:
	case kind == draftPage:
		var p db.WorkPage
		p, err = currentPage(ctx, q, o.ID, id)
		out.id = p.ID
	default:
		var t db.WorkTask
		t, err = q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: o.ID, Uuid: id})
		out.id = t.ID
	}
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, model.ErrPageNotFound) {
		err = model.ErrTaskNotFound
	}
	return out, err
}

func parseDraft(document string) (kind string, org, id uuid.UUID, ok bool) {
	parts := strings.Split(document, ":")
	if len(parts) != 3 || parts[0] != draftTask && parts[0] != draftPage {
		return "", org, id, false
	}
	org, orgErr := uuid.Parse(parts[1])
	id, idErr := uuid.Parse(parts[2])
	return parts[0], org, id, orgErr == nil && idErr == nil
}
