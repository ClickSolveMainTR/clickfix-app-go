package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/access"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The waiting box of a project (TMS-50) has the mail of people the project did
// not invite. Approving one is Link; whoever sees a request there sees it here.

// waitingReason says why a mail has to wait, or "" when it is a request.
func waitingReason(ctx context.Context, q *db.Queries, p db.WorkProject, from channels.Sender) (string, error) {
	if !from.Verified {
		return model.WaitingUnverified, nil
	}
	email, ok := portalEmail(from.Email)
	if !ok {
		return model.WaitingUninvited, nil
	}
	invited, err := q.IsWorkProjectCustomer(ctx, db.IsWorkProjectCustomerParams{OrganizationID: p.OrganizationID, ProjectID: p.ID, Email: email})
	if err != nil || invited {
		return "", err
	}
	return model.WaitingUninvited, nil
}

// putWaiting runs in the transaction that stores the first message.
func putWaiting(ctx context.Context, q *db.Queries, inbox uuid.UUID, conv db.Conversation, p db.WorkProject, reason string) error {
	if err := q.AddWorkWaitingRequest(ctx, db.AddWorkWaitingRequestParams{
		OrganizationID: p.OrganizationID, ConversationID: conv.ID, ProjectID: p.ID, Reason: reason,
	}); err != nil {
		return err
	}
	ev, err := events.NewDomain(events.WorkRequestWaiting, p.OrganizationID, events.WorkPayload{EntityUUID: conv.Uuid})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_request", &conv.ID, &conv.Uuid)); err != nil {
		return err
	}
	return audit.Append(ctx, q, p.OrganizationID, audit.Entry{
		Actor: audit.System(), Action: model.RequestResource + ".waiting", Resource: model.RequestResource, ResourceUUID: conv.Uuid,
		Payload: map[string]any{"project_uuid": p.Uuid.String(), "inbox_uuid": inbox.String(), "reason": reason},
	})
}

// Waiting returns the latest mail that waits in a project, and how much there
// is. Like requests it needs the project and the conversation.
func (s *Requests) Waiting(ctx context.Context, c Caller, project uuid.UUID, limit int32) ([]model.WaitingRequest, int64, error) {
	p, err := s.projects.load(ctx, c.Org.ID, c.User, project, authz.CanView)
	if err != nil {
		return nil, 0, err
	}
	v, err := access.For(ctx, s.q(), c.Org, c.User)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q().ListWorkWaitingRequests(ctx, db.ListWorkWaitingRequestsParams{
		OrganizationID: c.Org.ID, ProjectID: p.ID, SeeAll: v.All, ViewerID: c.User, ViewerTeamIds: v.Teams(), LimitCount: limit,
	})
	if err != nil {
		return nil, 0, err
	}
	var total int64
	out := make([]model.WaitingRequest, 0, len(rows))
	for _, r := range rows {
		total = r.Total
		out = append(out, model.WaitingRequest{
			UUID: r.Uuid, Number: r.Number, Subject: r.Subject, Preview: r.LastMessagePreview, Email: r.ContactEmail,
			Contact: model.NamedRef{UUID: r.ContactUuid, Name: r.ContactName}, Reason: r.Reason, CreatedAt: r.CreatedAt.Time.UTC(),
		})
	}
	return out, total, nil
}

// waiting is Get for a conversation without a project.
func (s *Requests) waiting(ctx context.Context, c Caller, conv db.Conversation) (model.RequestLink, error) {
	w, err := s.q().GetWorkWaitingRequest(ctx, db.GetWorkWaitingRequestParams{OrganizationID: c.Org.ID, ConversationID: conv.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.RequestLink{}, nil
	}
	if err != nil {
		return model.RequestLink{}, err
	}
	may := func(relation string) (bool, error) {
		return s.projects.check.Check(ctx, c.Org.ID, authz.User(c.User), relation, object(w.ProjectID))
	}
	if sees, err := may(authz.CanView); err != nil || !sees {
		return model.RequestLink{}, err
	}
	out := model.RequestLink{Waiting: &model.RequestWaiting{
		Project: model.ProjectRef{UUID: w.ProjectUuid, Key: w.ProjectKey, Name: w.ProjectName}, Reason: w.Reason,
	}}
	if c.Org.Has(rbac.PermTenantConversationsManage) && !w.Archived {
		out.CanEdit, err = may(authz.CanEdit)
	}
	return out, err
}

// Reject takes a mail out of the waiting box. The conversation stays in the
// inbox as it is: closing it could send a survey to somebody nobody knows.
func (s *Requests) Reject(ctx context.Context, c Caller, id uuid.UUID) (*model.RequestChange, error) {
	conv, linked, _, err := s.conversation(ctx, c, id)
	if err != nil {
		return nil, err
	}
	if linked != nil { // somebody approved it meanwhile
		return nil, model.ErrRequestChanged
	}
	arg := db.GetWorkWaitingRequestParams{OrganizationID: c.Org.ID, ConversationID: conv.ID}
	w, err := s.q().GetWorkWaitingRequest(ctx, arg)
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrProjectRequestNotFound
	}
	if err != nil {
		return nil, err
	}
	err = s.projects.allow(ctx, c.Org.ID, c.User, w.ProjectID, authz.CanEdit)
	if errors.Is(err, model.ErrProjectNotFound) {
		err = model.ErrProjectRequestNotFound
	}
	if err != nil {
		return nil, err
	}
	var change *model.RequestChange
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := s.lockConversation(ctx, q, conv); err != nil {
			return err
		}
		p, err := s.lock(ctx, q, c.Org.ID, w.ProjectID)
		if err != nil {
			return err
		}
		cur, err := q.GetWorkWaitingRequest(ctx, arg)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && cur.ProjectID != w.ProjectID {
			return model.ErrRequestChanged
		}
		if err != nil {
			return err
		}
		if _, err := q.DeleteWorkWaitingRequest(ctx, db.DeleteWorkWaitingRequestParams(arg)); err != nil {
			return err
		}
		change = requestChange("rejected", p)
		change.Payload["reason"] = cur.Reason
		return s.write(ctx, q, c, conv, events.WorkRequestRejected, change)
	})
	if err != nil {
		return nil, err
	}
	return change, nil
}
