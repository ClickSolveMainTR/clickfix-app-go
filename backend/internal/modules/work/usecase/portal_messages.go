package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	attachmentsmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/model"
	convrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PortalInbox takes what customers write into the inbox (TMS-47).
type PortalInbox interface {
	ReceivePortal(ctx context.Context, in convusecase.PortalMessage) (convusecase.PortalReceived, error)
}

// PortalFile is a file of a message that is being sent.
type PortalFile struct {
	Name, ContentType string
	Open              func() (io.ReadCloser, error)
}

// WithInbox lets customers open requests, answer them and read the files.
func (s *PortalRequests) WithInbox(inbox PortalInbox, files Files) *PortalRequests {
	s.inbox, s.files = inbox, files
	return s
}

// Categories returns what a new request of the project can be about.
func (s *PortalRequests) Categories(ctx context.Context, org int64, me model.PortalMe, project uuid.UUID) ([]model.PortalCategory, error) {
	p, err := s.project(ctx, s.q, org, me, project)
	if err != nil {
		return nil, err
	}
	sets, rows, err := effectiveSets(ctx, s.q, org, int8Of(p.OwnerDepartmentID), int8Of(p.ID))
	if err != nil {
		return nil, err
	}
	out := []model.PortalCategory{}
	for _, it := range itemsOf(sets, rows, model.ConfigRequestCategory) {
		out = append(out, model.PortalCategory{UUID: it.Uuid, PortalLabel: model.PortalLabel{Name: it.Name, Color: it.Color}})
	}
	return out, nil
}

// MayCreate tells whether the customer may open a request in the project, and
// how large its files may be together. It is asked before the body is read.
func (s *PortalRequests) MayCreate(ctx context.Context, org int64, me model.PortalMe, project uuid.UUID) (int64, error) {
	p, err := s.project(ctx, s.q, org, me, project)
	if err != nil {
		return 0, err
	}
	if p.ArchivedAt.Valid {
		return 0, model.ErrArchived
	}
	return s.files.MaxFileBytes(ctx, org)
}

// MayReply is MayCreate for an answer to a request. Whoever sees a request may
// answer it: with the role all also those of their colleagues.
func (s *PortalRequests) MayReply(ctx context.Context, org int64, me model.PortalMe, id uuid.UUID) (int64, error) {
	if _, err := s.conversation(ctx, s.q, org, me, id); err != nil {
		return 0, err
	}
	return s.files.MaxFileBytes(ctx, org)
}

// Create opens a request in a project of the customer: a new conversation in
// the portal's inbox. The change is nil when the same request was sent before.
func (s *PortalRequests) Create(ctx context.Context, org orgctx.Scope, me model.PortalMe, project uuid.UUID, in model.PortalRequestInput, files []PortalFile) (model.PortalRequest, *model.RequestChange, error) {
	in.Subject = strings.TrimSpace(in.Subject)
	if n := utf8.RuneCountInString(in.Subject); n == 0 || n > maxRequestSubject {
		return model.PortalRequest{}, nil, invalid("subject", "invalid", fmt.Sprintf("1-%d characters", maxRequestSubject))
	}
	if strings.TrimSpace(in.Content) == "" {
		return model.PortalRequest{}, nil, invalid("content", "required", "say what it is about")
	}
	p, err := s.project(ctx, s.q, org.ID, me, project)
	if err != nil {
		return model.PortalRequest{}, nil, err
	}
	change := requestChange("opened", p)
	got, err := s.receive(ctx, org, me, in.PortalMessageInput, files, convusecase.PortalMessage{
		Subject: in.Subject,
		Before: func(ctx context.Context, tx *convrepository.Tx) error {
			// They may have left the project while the files were stored.
			_, err := s.project(ctx, tx.Q, org.ID, me, project)
			return err
		},
		After: func(ctx context.Context, tx *convrepository.Tx, conv db.Conversation) error {
			if err := tx.Q.LockWorkConfigShared(ctx, org.ID); err != nil {
				return err
			}
			cur, err := lockOpen(ctx, tx.Q, org.ID, p.ID)
			if err != nil {
				return err
			}
			if err := setRequestProject(ctx, tx.Q, 0, conv, cur, in.CategoryUUID); err != nil {
				return err
			}
			ev, err := events.NewDomain(events.WorkRequestCreated, org.ID, events.WorkPayload{EntityUUID: conv.Uuid})
			if err != nil {
				return err
			}
			if err := outbox.EnqueueQueries(ctx, tx.Q, ev.WithEntity("work_request", &conv.ID, &conv.Uuid)); err != nil {
				return err
			}
			return audit.Append(ctx, tx.Q, org.ID, audit.Entry{
				Actor: audit.Customer(me.AccountID), Action: model.RequestResource + "." + change.Action, Resource: model.RequestResource,
				ResourceUUID: conv.Uuid, Payload: change.Payload,
			})
		},
	})
	if err != nil {
		return model.PortalRequest{}, nil, err
	}
	if got.Duplicate {
		change = nil
	}
	out, err := s.Get(ctx, org.ID, me, got.Conversation.Uuid)
	return out, change, err
}

// Reply adds a message to a request and returns the request, which a message
// opens again when it was resolved.
func (s *PortalRequests) Reply(ctx context.Context, org orgctx.Scope, me model.PortalMe, id uuid.UUID, in model.PortalMessageInput, files []PortalFile) (model.PortalRequest, error) {
	conv, err := s.conversation(ctx, s.q, org.ID, me, id)
	if err != nil {
		return model.PortalRequest{}, err
	}
	if strings.TrimSpace(in.Content) == "" && len(files) == 0 {
		return model.PortalRequest{}, invalid("content", "required", "write a message or add a file")
	}
	if _, err := s.receive(ctx, org, me, in, files, convusecase.PortalMessage{
		ConversationID: conv,
		Before: func(ctx context.Context, tx *convrepository.Tx) error {
			// It may have been merged or unlinked while the files were stored.
			_, err := s.conversation(ctx, tx.Q, org.ID, me, id)
			return err
		},
	}); err != nil {
		return model.PortalRequest{}, err
	}
	return s.Get(ctx, org.ID, me, id)
}

// receive stores the files and then the message. A file that is refused, or a
// message that is, leaves nothing behind.
func (s *PortalRequests) receive(ctx context.Context, org orgctx.Scope, me model.PortalMe, in model.PortalMessageInput, files []PortalFile, m convusecase.PortalMessage) (out convusecase.PortalReceived, err error) {
	if utf8.RuneCountInString(strings.TrimSpace(in.Content)) > convusecase.MaxMessageLength {
		return out, invalid("content", "too_long", fmt.Sprintf("at most %d characters", convusecase.MaxMessageLength))
	}
	if in.Key == uuid.Nil {
		return out, invalid("key", "required", "a uuid that is new for each message")
	}
	if len(files) > model.MaxPortalFiles {
		return out, invalid("files", "too_many", fmt.Sprintf("at most %d files", model.MaxPortalFiles))
	}
	defer func() {
		if err != nil || out.Duplicate {
			s.drop(context.WithoutCancel(ctx), org.ID, m.Files)
		}
	}()
	for _, f := range files {
		id, err := s.store(ctx, org, f)
		if err != nil {
			return out, err
		}
		m.Files = append(m.Files, id)
	}
	m.OrganizationID, m.ContactID, m.Content, m.Key = org.ID, me.ContactID, in.Content, in.Key
	out, err = s.inbox.ReceivePortal(ctx, m)
	switch {
	case errors.Is(err, convusecase.ErrChannelClosed):
		err = model.ErrPortalPaused
	case errors.Is(err, convusecase.ErrNotFound):
		err = model.ErrProjectRequestNotFound
	}
	return out, err
}

func (s *PortalRequests) store(ctx context.Context, org orgctx.Scope, f PortalFile) (uuid.UUID, error) {
	body, err := f.Open()
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = body.Close() }()
	a, err := s.files.Upload(ctx, attachmentsmodel.UploadInput{
		OrganizationID: org.ID, OrganizationUUID: org.UUID, Filename: f.Name, DeclaredType: f.ContentType, Body: body,
	})
	return a.UUID, err
}

func (s *PortalRequests) drop(ctx context.Context, org int64, files []uuid.UUID) {
	for _, id := range files {
		if row, err := s.q.SoftDeleteAttachment(ctx, db.SoftDeleteAttachmentParams{OrganizationID: org, Uuid: id}); err == nil {
			s.files.RemoveBytes(ctx, row)
		}
	}
}

// FileURL returns a short-lived link to a file of a message the customer sees.
func (s *PortalRequests) FileURL(ctx context.Context, org int64, me model.PortalMe, id, file uuid.UUID, variant string) (attachmentsmodel.SignedURL, error) {
	_, err := s.q.GetWorkPortalMessageFile(ctx, db.GetWorkPortalMessageFileParams{OrganizationID: org, AccountID: int8Of(me.AccountID), Uuid: id, FileUuid: file})
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrAttachmentNotFound
	}
	if err != nil {
		return attachmentsmodel.SignedURL{}, err
	}
	return s.files.SignedURL(ctx, org, file, variant, 0)
}

// project returns a project of the customer.
func (s *PortalRequests) project(ctx context.Context, q *db.Queries, org int64, me model.PortalMe, id uuid.UUID) (db.WorkProject, error) {
	pid, err := q.GetWorkPortalProjectID(ctx, db.GetWorkPortalProjectIDParams{OrganizationID: org, Uuid: id, AccountID: int8Of(me.AccountID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.WorkProject{}, model.ErrProjectNotFound
	}
	if err != nil {
		return db.WorkProject{}, err
	}
	return q.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: pid})
}

// conversation returns the conversation of a request the customer sees.
func (s *PortalRequests) conversation(ctx context.Context, q *db.Queries, org int64, me model.PortalMe, id uuid.UUID) (int64, error) {
	conv, err := q.GetWorkPortalConversationID(ctx, db.GetWorkPortalConversationIDParams{OrganizationID: org, AccountID: int8Of(me.AccountID), Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrProjectRequestNotFound
	}
	return conv, err
}
