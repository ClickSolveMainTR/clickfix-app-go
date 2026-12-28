package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// PortalRequests shows customers their projects and requests (TMS-46). What
// they see is decided in one place, the view work_portal_visible_requests;
// anything else is answered as if it did not exist.
type PortalRequests struct {
	q     *db.Queries
	inbox PortalInbox
	files Files
}

// NewPortalRequests builds the use case.
func NewPortalRequests(q *db.Queries) *PortalRequests { return &PortalRequests{q: q} }

// Projects returns the projects of the customer.
func (s *PortalRequests) Projects(ctx context.Context, org int64, me model.PortalMe) ([]model.PortalProject, error) {
	rows, err := s.q.ListWorkPortalProjects(ctx, db.ListWorkPortalProjectsParams{OrganizationID: org, AccountID: int8Of(me.AccountID)})
	if err != nil {
		return nil, err
	}
	out := make([]model.PortalProject, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.PortalProject{UUID: r.Uuid, Name: r.Name, Role: r.Role, Archived: r.Archived})
	}
	return out, nil
}

// List returns the requests of a project the customer sees, newest first.
func (s *PortalRequests) List(ctx context.Context, org int64, me model.PortalMe, project uuid.UUID, limit, offset int32) ([]model.PortalRequest, int64, error) {
	account := int8Of(me.AccountID)
	id, err := s.q.GetWorkPortalProjectID(ctx, db.GetWorkPortalProjectIDParams{OrganizationID: org, Uuid: project, AccountID: account})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, model.ErrProjectNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListWorkPortalRequests(ctx, db.ListWorkPortalRequestsParams{
		OrganizationID: org, AccountID: account, ProjectID: int8Of(id), LimitCount: limit, OffsetCount: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.PortalRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPortalRequest(r))
	}
	total, err := s.q.CountWorkPortalRequests(ctx, db.CountWorkPortalRequestsParams{OrganizationID: org, AccountID: account, ProjectID: id})
	return out, total, err
}

// Get returns one request.
func (s *PortalRequests) Get(ctx context.Context, org int64, me model.PortalMe, id uuid.UUID) (model.PortalRequest, error) {
	rows, err := s.q.ListWorkPortalRequests(ctx, db.ListWorkPortalRequestsParams{
		OrganizationID: org, AccountID: int8Of(me.AccountID), Uuid: pgtype.UUID{Bytes: id, Valid: true}, LimitCount: 1,
	})
	if err != nil {
		return model.PortalRequest{}, err
	}
	if len(rows) == 0 {
		return model.PortalRequest{}, model.ErrProjectRequestNotFound
	}
	return toPortalRequest(rows[0]), nil
}

// Messages returns what the customers wrote and were answered, newest first.
func (s *PortalRequests) Messages(ctx context.Context, org int64, me model.PortalMe, id uuid.UUID, limit, offset int32) (model.PortalMessages, error) {
	out := model.PortalMessages{Items: []model.PortalMessage{}}
	if _, err := s.Get(ctx, org, me, id); err != nil {
		return out, err
	}
	rows, err := s.q.ListWorkPortalMessages(ctx, db.ListWorkPortalMessagesParams{
		OrganizationID: org, AccountID: int8Of(me.AccountID), Uuid: id, LimitCount: limit + 1, OffsetCount: offset,
	})
	if err != nil {
		return out, err
	}
	if out.HasMore = len(rows) > int(limit); out.HasMore {
		rows = rows[:limit]
	}
	owners := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		owners = append(owners, r.Uuid)
	}
	files, err := s.q.ListMessageAttachmentsByOwners(ctx, db.ListMessageAttachmentsByOwnersParams{OrganizationID: org, OwnerIds: owners})
	if err != nil {
		return out, err
	}
	of := map[uuid.UUID][]model.PortalAttachment{}
	for _, f := range files {
		of[f.OwnerID.Bytes] = append(of[f.OwnerID.Bytes], model.PortalAttachment{
			UUID: f.Uuid, Filename: f.Filename, ContentType: f.ContentType, SizeBytes: f.SizeBytes, HasThumbnail: f.ThumbKey.Valid,
		})
	}
	for _, r := range rows {
		m := model.PortalMessage{UUID: r.Uuid, Sender: model.PortalSenderSupport, Content: r.Content, CreatedAt: r.CreatedAt.Time, EditedAt: timePtr(r.EditedAt), Attachments: of[r.Uuid]}
		if m.Attachments == nil {
			m.Attachments = []model.PortalAttachment{}
		}
		if r.Direction == "in" {
			m.Sender = model.PortalSenderCustomer
			if r.ContactName.Valid {
				m.SenderName = &r.ContactName.String
			}
		}
		out.Items = append(out.Items, m)
	}
	return out, nil
}

func toPortalRequest(r db.ListWorkPortalRequestsRow) model.PortalRequest {
	out := model.PortalRequest{
		UUID: r.Uuid, Number: r.Number, Subject: r.Subject, Project: model.NamedRef{UUID: r.ProjectUuid, Name: r.ProjectName},
		Status:      model.PortalStatus{PortalLabel: model.PortalLabel{Name: r.StatusName, Color: r.StatusColor}, Category: r.StatusCategory.String},
		ContactName: r.ContactName, Own: r.Own, CreatedAt: r.CreatedAt.Time,
	}
	if r.CategoryName.Valid {
		out.Category = &model.PortalLabel{Name: r.CategoryName.String, Color: r.CategoryColor.String}
	}
	return out
}
