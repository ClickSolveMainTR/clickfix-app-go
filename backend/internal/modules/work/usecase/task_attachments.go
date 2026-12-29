package usecase

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	attachmentsmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/model"
	attachmentsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Files is the part of the attachments service tasks use: it checks, scans and
// stores the bytes (TMS-25).
type Files interface {
	Upload(ctx context.Context, in attachmentsmodel.UploadInput) (attachmentsmodel.Attachment, error)
	SignedURL(ctx context.Context, org int64, id uuid.UUID, variant string, ttl time.Duration) (attachmentsmodel.SignedURL, error)
	MaxFileBytes(ctx context.Context, org int64) (int64, error)
	RemoveBytes(ctx context.Context, rows ...db.Attachment)
}

// WithFiles sets where the files of tasks are kept.
func (s *Tasks) WithFiles(f Files) *Tasks {
	s.files = f
	return s
}

// Attachments returns the files of a task, newest first, to whoever sees it.
func (s *Tasks) Attachments(ctx context.Context, org, user int64, task uuid.UUID, limit, offset int32) ([]model.TaskAttachment, int64, error) {
	t, err := s.load(ctx, org, user, task, authz.CanView)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.readAttachments(ctx, user, t, db.ListWorkTaskAttachmentsParams{OrganizationID: org, TaskUuid: t.Uuid, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.projects.q.CountWorkTaskAttachments(ctx, db.CountWorkTaskAttachmentsParams{OrganizationID: org, TaskUuid: t.Uuid})
	return out, total, err
}

func (s *Tasks) readAttachments(ctx context.Context, user int64, t db.WorkTask, arg db.ListWorkTaskAttachmentsParams) ([]model.TaskAttachment, error) {
	rows, err := s.projects.q.ListWorkTaskAttachments(ctx, arg)
	if err != nil {
		return nil, err
	}
	p, err := s.projects.q.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: arg.OrganizationID, ID: t.ProjectID})
	if err != nil {
		return nil, err
	}
	open, manager := !p.ArchivedAt.Valid, false
	if open {
		if manager, err = s.projects.check.Check(ctx, arg.OrganizationID, authz.User(user), authz.CanManage, object(p.ID)); err != nil {
			return nil, err
		}
	}
	out := make([]model.TaskAttachment, 0, len(rows))
	for _, r := range rows {
		a := model.TaskAttachment{
			UUID: r.Uuid, Filename: r.Filename, ContentType: r.ContentType, SizeBytes: r.SizeBytes, HasThumbnail: r.HasThumbnail,
			Quarantined: !attachmentsmodel.Readable(r.ScanStatus), CreatedAt: r.CreatedAt.Time,
			CanDelete: open && (manager || r.UploadedBy.Valid && r.UploadedBy.Int64 == user),
		}
		if r.UploaderUuid.Valid {
			a.Uploader = &model.UserRef{UUID: r.UploaderUuid.Bytes, Name: r.UploaderName.String, Surname: r.UploaderSurname.String}
		}
		out = append(out, a)
	}
	return out, nil
}

// findAttachment returns a file of a task the user sees.
func (s *Tasks) findAttachment(ctx context.Context, org, user int64, task, id uuid.UUID) (db.WorkTask, model.TaskAttachment, error) {
	t, err := s.load(ctx, org, user, task, authz.CanView)
	if err != nil {
		return t, model.TaskAttachment{}, err
	}
	out, err := s.readAttachments(ctx, user, t, db.ListWorkTaskAttachmentsParams{
		OrganizationID: org, TaskUuid: t.Uuid, Uuid: pgtype.UUID{Bytes: id, Valid: true}, LimitCount: 1,
	})
	if err != nil {
		return t, model.TaskAttachment{}, err
	}
	if len(out) == 0 {
		return t, model.TaskAttachment{}, model.ErrAttachmentNotFound
	}
	return t, out[0], nil
}

// MayAttach tells whether the user may add a file to the task, and how large
// it may be. It is asked before the body is read.
func (s *Tasks) MayAttach(ctx context.Context, org, user int64, task uuid.UUID) (int64, error) {
	t, err := s.load(ctx, org, user, task, authz.CanEdit)
	if err != nil {
		return 0, err
	}
	p, err := s.projects.q.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: t.ProjectID})
	if err != nil {
		return 0, err
	}
	if p.ArchivedAt.Valid {
		return 0, model.ErrArchived
	}
	return s.files.MaxFileBytes(ctx, org)
}

// Attach adds a file to the task and returns it with the code of the task. An
// infected file is kept in quarantine: it is returned together with
// attachmentsusecase.ErrInfected.
func (s *Tasks) Attach(ctx context.Context, org orgctx.Scope, user int64, task uuid.UUID, filename, contentType string, body io.Reader) (model.TaskAttachment, string, error) {
	t, err := s.load(ctx, org.ID, user, task, authz.CanEdit)
	if err != nil {
		return model.TaskAttachment{}, "", err
	}
	stored, err := s.files.Upload(ctx, attachmentsmodel.UploadInput{
		OrganizationID: org.ID, OrganizationUUID: org.UUID, UploaderID: user, Filename: filename, DeclaredType: contentType,
		OwnerType: attachmentsmodel.OwnerWorkTask, OwnerID: &t.Uuid, Quarantine: true, Body: body,
	})
	infected := errors.Is(err, attachmentsusecase.ErrInfected)
	if err != nil && !infected {
		return model.TaskAttachment{}, "", err
	}
	event, action := events.WorkAttachmentCreated, "attachment_added"
	if infected {
		event, action = events.WorkAttachmentQuarantined, "attachment_quarantined"
	}
	code, changeErr := s.changeAttachment(ctx, user, t, stored.UUID, event, action, func(*db.Queries) error { return nil })
	if changeErr != nil { // the task was deleted or the project archived meanwhile
		s.dropAttachment(context.WithoutCancel(ctx), org.ID, stored.UUID)
		return model.TaskAttachment{}, "", changeErr
	}
	_, out, readErr := s.findAttachment(ctx, org.ID, user, task, stored.UUID)
	if readErr != nil {
		return model.TaskAttachment{}, "", readErr
	}
	return out, code, err
}

// dropAttachment takes back a file that was stored but not added to its task.
// Deleting the task may have done so already.
func (s *Tasks) dropAttachment(ctx context.Context, org int64, id uuid.UUID) {
	if row, err := s.projects.q.SoftDeleteAttachment(ctx, db.SoftDeleteAttachmentParams{OrganizationID: org, Uuid: id}); err == nil {
		s.files.RemoveBytes(ctx, row)
	}
}

// AttachmentURL returns a short-lived link to a file of a task the user sees.
func (s *Tasks) AttachmentURL(ctx context.Context, org, user int64, task, id uuid.UUID, variant string) (attachmentsmodel.SignedURL, error) {
	_, a, err := s.findAttachment(ctx, org, user, task, id)
	if err != nil {
		return attachmentsmodel.SignedURL{}, err
	}
	if a.Quarantined {
		return attachmentsmodel.SignedURL{}, model.ErrQuarantined
	}
	return s.files.SignedURL(ctx, org, id, variant, 0)
}

// DeleteAttachment removes a file and returns the code of the task. The
// uploader and a manager of the project may.
func (s *Tasks) DeleteAttachment(ctx context.Context, org, user int64, task, id uuid.UUID) (string, error) {
	t, a, err := s.findAttachment(ctx, org, user, task, id)
	if err != nil {
		return "", err
	}
	var row db.Attachment
	code, err := s.changeAttachment(ctx, user, t, id, events.WorkAttachmentDeleted, "attachment_deleted", func(q *db.Queries) error {
		// CanDelete is false in an archived project as well; the lock has
		// answered that by now.
		if !a.CanDelete {
			return model.ErrAttachmentForbidden
		}
		row, err = q.SoftDeleteAttachment(ctx, db.SoftDeleteAttachmentParams{OrganizationID: org, Uuid: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrAttachmentNotFound
		}
		return err
	})
	if err != nil {
		return "", err
	}
	s.files.RemoveBytes(context.WithoutCancel(ctx), row)
	return code, nil
}

// changeAttachment runs fn with the project of the task locked, records the
// change and returns the code of the task.
func (s *Tasks) changeAttachment(ctx context.Context, user int64, t db.WorkTask, id uuid.UUID, event, action string, fn func(q *db.Queries) error) (string, error) {
	org, code := t.OrganizationID, ""
	err := s.write(ctx, org, t.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		// The task may have been deleted before the lock.
		if _, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: t.Uuid}); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrTaskNotFound
		} else if err != nil {
			return err
		}
		if err := fn(q); err != nil {
			return err
		}
		ev, err := events.NewDomain(event, org, events.WorkAttachmentPayload{EntityUUID: id, TaskUUID: t.Uuid})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_attachment", nil, &id).WithActor(user)); err != nil {
			return err
		}
		code = taskCode(p.Key, t.Number)
		return audit.Append(ctx, q, org, taskAudit(user, action, t.Uuid, map[string]any{"code": code, "attachment_uuid": id}))
	})
	return code, err
}
