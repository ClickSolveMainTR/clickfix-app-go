package teamchat

import (
	"context"
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/chatfiles"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	attachmentshandler "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/attachments/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/billing/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/supportops"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// message finds a message of a thread the actor takes part in.
func (s *Service) message(ctx context.Context, org, actor int64, id, message uuid.UUID) (db.InternalThread, db.ChatMessageByUUIDRow, error) {
	var m db.ChatMessageByUUIDRow
	t, err := s.Thread(ctx, org, actor, id)
	if err != nil {
		return t, m, err
	}
	m, err = s.Repo.Q.ChatMessageByUUID(ctx, db.ChatMessageByUUIDParams{OrganizationID: org, ThreadID: t.ID, Uuid: message})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && m.DeletedAt.Valid {
		return t, m, chatfiles.ErrNotFound
	}
	return t, m, err
}

// mayAttach allows the sender of a message in an open thread to add files.
func (s *Service) mayAttach(ctx context.Context, org, actor int64, id, message uuid.UUID) (db.InternalThread, error) {
	t, m, err := s.message(ctx, org, actor, id, message)
	if err != nil {
		return t, err
	}
	if t.ClosedAt.Valid {
		return t, supportops.ErrConflict
	}
	if m.SenderID != actor {
		return t, supportops.ErrDenied
	}
	return t, nil
}

func registerFileRoutes(rt supportops.Router, s *Service) {
	const base = "POST /v1/tenant/team-chat/{uuid}/messages/{messageUuid}/attachments"
	rt.TenantRaw(base, "tenant.team_chat.use", func(w http.ResponseWriter, r *http.Request) {
		message, err := uuid.Parse(r.PathValue("messageUuid"))
		if err != nil {
			supportops.Fail(w, r, supportops.ErrInvalid)
			return
		}
		org, actor := orgctx.Must(r.Context()), supportops.Actor(r.Context())
		t, err := s.mayAttach(r.Context(), org.ID, actor, supportops.ID(r), message)
		if err != nil {
			writeFileError(w, r, err)
			return
		}
		limit, err := s.Files.MaxFileBytes(r.Context(), org.ID)
		if err != nil {
			writeFileError(w, r, err)
			return
		}
		body, header, done, ok := attachmentshandler.FormFile(w, r, limit)
		if !ok {
			return
		}
		defer done()
		file, err := chatfiles.Add(r.Context(), s.Repo.Q, s.Files, org, actor, message, header.Filename, header.Header.Get("Content-Type"), body)
		if err != nil && !errors.Is(err, chatfiles.ErrQuarantined) {
			writeFileError(w, r, err)
			return
		}
		supportops.Record(rt.Activity, r, "teamchat.attachment_added", &file.UUID)
		if emitErr := s.Repo.Within(r.Context(), func(repo *repository.Repository) error {
			return repo.Emit(r.Context(), events.New("teamchat.changed").WithOrganization(org.ID).WithActor(actor).WithEntity("internal_thread", &t.ID, &t.Uuid))
		}); emitErr != nil {
			writeFileError(w, r, emitErr)
			return
		}
		if err != nil {
			writeFileError(w, r, err)
			return
		}
		response.JSON(w, r, http.StatusCreated, file)
	})
	rt.TenantRaw(base+"/{attachmentUuid}/signed-url", "tenant.team_chat.use", func(w http.ResponseWriter, r *http.Request) {
		message, err1 := uuid.Parse(r.PathValue("messageUuid"))
		file, err2 := uuid.Parse(r.PathValue("attachmentUuid"))
		if err1 != nil || err2 != nil {
			supportops.Fail(w, r, supportops.ErrInvalid)
			return
		}
		org := orgctx.Must(r.Context()).ID
		if _, _, err := s.message(r.Context(), org, supportops.Actor(r.Context()), supportops.ID(r), message); err != nil {
			writeFileError(w, r, err)
			return
		}
		out, err := chatfiles.URL(r.Context(), s.Repo.Q, s.Files, org, message, file)
		if err != nil {
			writeFileError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		response.JSON(w, r, http.StatusOK, out)
	})
}

// writeFileError answers like the attachments module for its own errors.
func writeFileError(w http.ResponseWriter, r *http.Request, err error) {
	if attachmentshandler.Owns(err) {
		attachmentshandler.WriteError(w, r, err)
		return
	}
	if errors.Is(err, chatfiles.ErrTooMany) {
		err = supportops.ErrConflict
	}
	supportops.Fail(w, r, err)
}

type messageWithFiles struct {
	db.ChatMessagesRow
	Files []chatfiles.File `json:"files,omitempty"`
}

type replyWithFiles struct {
	db.ChatRepliesRow
	Files []chatfiles.File `json:"files,omitempty"`
}

func (s *Service) messagesWithFiles(ctx context.Context, org int64, rows []db.ChatMessagesRow) ([]messageWithFiles, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, m := range rows {
		ids[i] = m.Uuid
	}
	files, err := chatfiles.List(ctx, s.Repo.Q, org, ids)
	if err != nil {
		return nil, err
	}
	out := make([]messageWithFiles, len(rows))
	for i, m := range rows {
		out[i] = messageWithFiles{m, files[m.Uuid]}
	}
	return out, nil
}

func (s *Service) repliesWithFiles(ctx context.Context, org int64, rows []db.ChatRepliesRow) ([]replyWithFiles, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, m := range rows {
		ids[i] = m.Uuid
	}
	files, err := chatfiles.List(ctx, s.Repo.Q, org, ids)
	if err != nil {
		return nil, err
	}
	out := make([]replyWithFiles, len(rows))
	for i, m := range rows {
		out[i] = replyWithFiles{m, files[m.Uuid]}
	}
	return out, nil
}
