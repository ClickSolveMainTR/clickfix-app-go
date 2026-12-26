// Package chatfiles keeps the files of chat messages (TMS-41), for the team
// chat and the work channels. It stores and links; the caller has already
// decided that the user may see or write the message.
package chatfiles

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	attachmentsmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/model"
	attachmentsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
)

// MaxPerMessage is how many files one message carries.
const MaxPerMessage = 10

var (
	ErrNotFound    = attachmentsusecase.ErrNotFound
	ErrTooMany     = errors.New("chat files: too many files on one message")
	ErrQuarantined = attachmentsusecase.ErrInfected
)

// Store is the part of the attachments service chats use.
type Store interface {
	Upload(ctx context.Context, in attachmentsmodel.UploadInput) (attachmentsmodel.Attachment, error)
	SignedURL(ctx context.Context, org int64, id uuid.UUID, variant string, ttl time.Duration) (attachmentsmodel.SignedURL, error)
	MaxFileBytes(ctx context.Context, org int64) (int64, error)
	RemoveBytes(ctx context.Context, rows ...db.Attachment)
}

// File is a file of a message as the chats return it.
type File struct {
	UUID        uuid.UUID `json:"uuid"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	// Quarantined files failed the scan and cannot be downloaded.
	Quarantined bool `json:"quarantined"`
}

// List returns the files of the messages, oldest first.
func List(ctx context.Context, q *db.Queries, org int64, messages []uuid.UUID) (map[uuid.UUID][]File, error) {
	out := map[uuid.UUID][]File{}
	if len(messages) == 0 {
		return out, nil
	}
	rows, err := q.ListChatFiles(ctx, db.ListChatFilesParams{OrganizationID: org, MessageUuids: messages})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		m := uuid.UUID(r.OwnerID.Bytes)
		out[m] = append(out[m], File{
			UUID: r.Uuid, Filename: r.Filename, ContentType: r.ContentType, SizeBytes: r.SizeBytes,
			Quarantined: !attachmentsmodel.Readable(r.ScanStatus),
		})
	}
	return out, nil
}

// Add scans and stores a file on a message. An infected file is kept in
// quarantine: it is returned together with ErrQuarantined.
func Add(ctx context.Context, q *db.Queries, store Store, org orgctx.Scope, user int64, message uuid.UUID, filename, contentType string, body io.Reader) (File, error) {
	existing, err := List(ctx, q, org.ID, []uuid.UUID{message})
	if err != nil {
		return File{}, err
	}
	if len(existing[message]) >= MaxPerMessage {
		return File{}, ErrTooMany
	}
	a, err := store.Upload(ctx, attachmentsmodel.UploadInput{
		OrganizationID: org.ID, OrganizationUUID: org.UUID, UploaderID: user, Filename: filename, DeclaredType: contentType,
		OwnerType: attachmentsmodel.OwnerChatMessage, OwnerID: &message, Quarantine: true, Body: body,
	})
	if err != nil && !errors.Is(err, ErrQuarantined) {
		return File{}, err
	}
	return File{
		UUID: a.UUID, Filename: a.Filename, ContentType: a.ContentType, SizeBytes: a.SizeBytes,
		Quarantined: !attachmentsmodel.Readable(a.ScanStatus),
	}, err
}

// URL returns a short-lived download link to a file of the message.
func URL(ctx context.Context, q *db.Queries, store Store, org int64, message, file uuid.UUID) (attachmentsmodel.SignedURL, error) {
	files, err := List(ctx, q, org, []uuid.UUID{message})
	if err != nil {
		return attachmentsmodel.SignedURL{}, err
	}
	for _, f := range files[message] {
		if f.UUID != file {
			continue
		}
		if f.Quarantined {
			return attachmentsmodel.SignedURL{}, ErrNotFound
		}
		return store.SignedURL(ctx, org, file, "", 0)
	}
	return attachmentsmodel.SignedURL{}, ErrNotFound
}
