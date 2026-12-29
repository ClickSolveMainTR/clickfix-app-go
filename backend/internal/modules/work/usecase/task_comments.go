package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	maxComment  = 10000
	maxMentions = 50
)

// Comments returns the comments on a task, newest first. Whoever sees the task
// reads them and may write one (TMS-24).
func (s *Tasks) Comments(ctx context.Context, org, user int64, task uuid.UUID, limit, offset int32) ([]model.Comment, int64, error) {
	t, err := s.load(ctx, org, user, task, authz.CanView)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.readComments(ctx, user, t, db.ListWorkCommentsParams{OrganizationID: org, TaskID: t.ID, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.projects.q.CountWorkComments(ctx, db.CountWorkCommentsParams{OrganizationID: org, TaskID: t.ID})
	return out, total, err
}

func (s *Tasks) readComments(ctx context.Context, user int64, t db.WorkTask, arg db.ListWorkCommentsParams) ([]model.Comment, error) {
	rows, err := s.projects.q.ListWorkComments(ctx, arg)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	mentions, err := s.projects.q.ListWorkCommentMentions(ctx, db.ListWorkCommentMentionsParams{OrganizationID: arg.OrganizationID, CommentIds: ids})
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
	out := make([]model.Comment, 0, len(rows))
	for _, r := range rows {
		mine := r.AuthorUserID.Valid && r.AuthorUserID.Int64 == user
		c := model.Comment{
			UUID: r.Uuid, Body: r.Body, Mentions: []model.UserRef{}, CreatedAt: r.CreatedAt.Time,
			CanEdit: open && mine, CanDelete: open && (mine || manager),
		}
		if r.AuthorUuid.Valid {
			c.Author = &model.UserRef{UUID: r.AuthorUuid.Bytes, Name: r.AuthorName.String, Surname: r.AuthorSurname.String}
		}
		if r.EditedAt.Valid {
			c.EditedAt = &r.EditedAt.Time
		}
		for _, m := range mentions {
			if m.CommentID == r.ID {
				c.Mentions = append(c.Mentions, model.UserRef{UUID: m.Uuid, Name: m.Name, Surname: m.Surname})
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Tasks) readComment(ctx context.Context, user int64, t db.WorkTask, id int64) (model.Comment, error) {
	out, err := s.readComments(ctx, user, t, db.ListWorkCommentsParams{OrganizationID: t.OrganizationID, TaskID: t.ID, ID: int8Of(id), LimitCount: 1})
	if err != nil {
		return model.Comment{}, err
	}
	if len(out) == 0 { // deleted meanwhile
		return model.Comment{}, model.ErrCommentNotFound
	}
	return out[0], nil
}

// CommentEdits returns the earlier texts of a comment, oldest first.
func (s *Tasks) CommentEdits(ctx context.Context, org, user int64, task, id uuid.UUID) ([]model.CommentEdit, error) {
	_, c, err := s.loadComment(ctx, org, user, task, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.projects.q.ListWorkCommentEdits(ctx, db.ListWorkCommentEditsParams{OrganizationID: org, CommentID: c.ID})
	if err != nil {
		return nil, err
	}
	out := make([]model.CommentEdit, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.CommentEdit{PreviousBody: r.PreviousBody, EditedAt: r.CreatedAt.Time})
	}
	return out, nil
}

// AddComment writes a comment and returns it with the code of the task.
func (s *Tasks) AddComment(ctx context.Context, org, user int64, task uuid.UUID, in model.CommentInput) (model.Comment, string, error) {
	t, err := s.load(ctx, org, user, task, authz.CanView)
	if err != nil {
		return model.Comment{}, "", err
	}
	if in.Body == nil {
		return model.Comment{}, "", invalid("body", "required", "body is required")
	}
	body, err := commentBody(*in.Body)
	if err != nil {
		return model.Comment{}, "", err
	}
	mentioned, err := s.mentions(ctx, t, nil, in.MentionUUIDs)
	if err != nil {
		return model.Comment{}, "", err
	}
	var id int64
	code, err := s.changeComment(ctx, user, t, func(q *db.Queries) (*commentChange, error) {
		c, err := q.CreateWorkComment(ctx, db.CreateWorkCommentParams{OrganizationID: org, TaskID: t.ID, AuthorUserID: int8Of(user), Body: body})
		if err != nil {
			return nil, err
		}
		id = c.ID
		err = q.SetWorkCommentMentions(ctx, db.SetWorkCommentMentionsParams{OrganizationID: org, CommentID: c.ID, UserIds: mentioned})
		return &commentChange{event: events.WorkCommentCreated, action: "comment_added", comment: c, mentioned: mentioned}, err
	})
	if err != nil {
		return model.Comment{}, "", err
	}
	out, err := s.readComment(ctx, user, t, id)
	return out, code, err
}

// EditComment changes the text or the mentions of the caller's own comment.
// The code is empty when nothing changed. Only people who were not mentioned
// before are told.
func (s *Tasks) EditComment(ctx context.Context, org, user int64, task, id uuid.UUID, in model.CommentInput) (model.Comment, string, error) {
	t, c, err := s.loadComment(ctx, org, user, task, id)
	if err != nil {
		return model.Comment{}, "", err
	}
	if !c.AuthorUserID.Valid || c.AuthorUserID.Int64 != user {
		return model.Comment{}, "", model.ErrCommentForbidden
	}
	body := ""
	if in.Body != nil {
		if body, err = commentBody(*in.Body); err != nil {
			return model.Comment{}, "", err
		}
	}
	mentionsOf := db.ListWorkCommentMentionsParams{OrganizationID: org, CommentIds: []int64{c.ID}}
	old, err := s.projects.q.ListWorkCommentMentions(ctx, mentionsOf)
	if err != nil {
		return model.Comment{}, "", err
	}
	known := make(map[uuid.UUID]int64, len(old))
	for _, m := range old {
		known[m.Uuid] = m.UserID
	}
	mentioned, err := s.mentions(ctx, t, known, in.MentionUUIDs)
	if err != nil {
		return model.Comment{}, "", err
	}
	code, err := s.changeComment(ctx, user, t, func(q *db.Queries) (*commentChange, error) {
		if c, err = findComment(ctx, q, t, id); err != nil { // deleted before the lock
			return nil, err
		}
		change := &commentChange{event: events.WorkCommentUpdated, action: "comment_edited", comment: c}
		if in.Body != nil && body != c.Body {
			if err := q.EditWorkComment(ctx, db.EditWorkCommentParams{OrganizationID: org, ID: c.ID, Body: body}); err != nil {
				return nil, err
			}
			change.fields = append(change.fields, "body")
		}
		if in.MentionUUIDs != nil {
			if old, err = q.ListWorkCommentMentions(ctx, mentionsOf); err != nil {
				return nil, err
			}
			for _, person := range mentioned {
				if !slices.ContainsFunc(old, func(m db.ListWorkCommentMentionsRow) bool { return m.UserID == person }) {
					change.mentioned = append(change.mentioned, person)
				}
			}
			if len(change.mentioned) > 0 || len(mentioned) != len(old) {
				if err := q.SetWorkCommentMentions(ctx, db.SetWorkCommentMentionsParams{OrganizationID: org, CommentID: c.ID, UserIds: mentioned}); err != nil {
					return nil, err
				}
				change.fields = append(change.fields, "mentions")
			}
		}
		if len(change.fields) == 0 {
			return nil, nil
		}
		return change, nil
	})
	if err != nil {
		return model.Comment{}, "", err
	}
	out, err := s.readComment(ctx, user, t, c.ID)
	return out, code, err
}

// DeleteComment removes a comment with its history and returns the code of the
// task.
func (s *Tasks) DeleteComment(ctx context.Context, org, user int64, task, id uuid.UUID) (string, error) {
	t, c, err := s.loadComment(ctx, org, user, task, id)
	if err != nil {
		return "", err
	}
	if !c.AuthorUserID.Valid || c.AuthorUserID.Int64 != user {
		manager, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanManage, object(t.ProjectID))
		if err != nil {
			return "", err
		}
		if !manager {
			return "", model.ErrCommentForbidden
		}
	}
	return s.changeComment(ctx, user, t, func(q *db.Queries) (*commentChange, error) {
		n, err := q.DeleteWorkComment(ctx, db.DeleteWorkCommentParams{OrganizationID: org, ID: c.ID})
		if err == nil && n == 0 {
			err = model.ErrCommentNotFound
		}
		return &commentChange{event: events.WorkCommentDeleted, action: "comment_deleted", comment: c}, err
	})
}

// commentChange is what the event and the audit log tell about a change.
type commentChange struct {
	event, action string
	comment       db.WorkComment
	fields        []string
	// mentioned are the people to tell.
	mentioned []int64
}

// changeComment runs fn with the project of the task locked, records the
// change and returns the code of the task; without a change it is empty. fn
// asks no permissions: that would take a second connection.
func (s *Tasks) changeComment(ctx context.Context, user int64, t db.WorkTask, fn func(q *db.Queries) (*commentChange, error)) (string, error) {
	org, code := t.OrganizationID, ""
	err := s.write(ctx, org, t.ProjectID, func(q *db.Queries, p db.WorkProject) error {
		// The task may have been deleted before the lock.
		if _, err := q.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: t.Uuid}); errors.Is(err, pgx.ErrNoRows) {
			return model.ErrTaskNotFound
		} else if err != nil {
			return err
		}
		change, err := fn(q)
		if err != nil || change == nil {
			return err
		}
		c := change.comment
		ev, err := events.NewDomain(change.event, org, events.WorkCommentPayload{EntityUUID: c.Uuid, TaskUUID: t.Uuid, ChangedFields: change.fields, MentionedUserIDs: change.mentioned})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_comment", &c.ID, &c.Uuid).WithActor(user)); err != nil {
			return err
		}
		code = taskCode(p.Key, t.Number)
		return audit.Append(ctx, q, org, taskAudit(user, change.action, t.Uuid, map[string]any{"code": code, "comment_uuid": c.Uuid}))
	})
	return code, err
}

// loadComment returns a comment on a task the user sees.
func (s *Tasks) loadComment(ctx context.Context, org, user int64, task, id uuid.UUID) (db.WorkTask, db.WorkComment, error) {
	t, err := s.load(ctx, org, user, task, authz.CanView)
	if err != nil {
		return t, db.WorkComment{}, err
	}
	c, err := findComment(ctx, s.projects.q, t, id)
	return t, c, err
}

func findComment(ctx context.Context, q *db.Queries, t db.WorkTask, id uuid.UUID) (db.WorkComment, error) {
	c, err := q.GetWorkCommentByUUID(ctx, db.GetWorkCommentByUUIDParams{OrganizationID: t.OrganizationID, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.TaskID != t.ID) {
		return c, model.ErrCommentNotFound
	}
	return c, err
}

func commentBody(in string) (string, error) {
	body := strings.TrimSpace(in)
	if n := utf8.RuneCountInString(body); n == 0 || n > maxComment {
		return "", invalid("body", "invalid", fmt.Sprintf("1-%d characters", maxComment))
	}
	return body, nil
}

// mentions returns the people a comment or a description mentions from now on.
// Who is not in old, mentioned before, must be able to see the task; the others may have lost that
// since.
func (s *Tasks) mentions(ctx context.Context, t db.WorkTask, old map[uuid.UUID]int64, in *[]uuid.UUID) ([]int64, error) {
	out := []int64{}
	if in == nil {
		return out, nil
	}
	if len(*in) > maxMentions {
		return nil, invalid("mention_uuids", "too_many", fmt.Sprintf("at most %d people", maxMentions))
	}
	for _, person := range *in {
		if id, ok := old[person]; ok {
			out = append(out, id)
			continue
		}
		id, err := s.projects.q.GetOrganizationMemberUserID(ctx, db.GetOrganizationMemberUserIDParams{OrganizationID: t.OrganizationID, UserUuid: person})
		ok := false
		if err == nil {
			ok, err = canView(ctx, s.projects.q, s.projects.check, id, t)
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if !ok {
			return nil, invalid("mention_uuids", "no_access", "the person cannot see the task")
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// canView asks whether somebody who is not the caller sees the task, so the
// outer gate (tenant.work.access) counts too.
func canView(ctx context.Context, q *db.Queries, check authz.Checker, user int64, t db.WorkTask) (bool, error) {
	ok, err := q.UserUsesWork(ctx, db.UserUsesWorkParams{OrganizationID: t.OrganizationID, UserID: user})
	if err != nil || !ok {
		return false, err
	}
	return seesAny(ctx, check, t.OrganizationID, user, taskObjects(t)...)
}
