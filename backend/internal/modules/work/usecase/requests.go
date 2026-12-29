package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/access"
	convmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/model"
	convrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	convusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxRequestSubject = 500

// Inbox opens and changes conversations: the inbox itself, so that a request
// goes through the same rules, timeline and events as any conversation.
type Inbox interface {
	Create(ctx context.Context, org int64, actor convusecase.Actor, in convusecase.CreateInput) (db.Conversation, error)
	Update(ctx context.Context, in convusecase.UpdateInput) (db.Conversation, error)
	Named(ctx context.Context, a convusecase.Actor) convusecase.Actor
}

// Requests is the use case of the requests of a project (TMS-46). A request is
// a conversation: somebody sees it when they see the project and also see that
// conversation in the inbox. Linking shows a conversation to nobody new.
type Requests struct {
	projects *Projects
	inbox    Inbox
}

// NewRequests builds the use case.
func NewRequests(projects *Projects, inbox Inbox) *Requests {
	return &Requests{projects: projects, inbox: inbox}
}

// Caller is who asks: requests need the inbox permissions as well.
type Caller struct {
	Org      orgctx.Scope
	User     int64
	UserUUID uuid.UUID
}

func (s *Requests) q() *db.Queries { return s.projects.q }

// List returns the requests of a project the caller sees in the inbox too.
func (s *Requests) List(ctx context.Context, c Caller, project uuid.UUID, f model.RequestFilter) ([]model.Request, int64, error) {
	p, err := s.projects.load(ctx, c.Org.ID, c.User, project, authz.CanView)
	if err != nil {
		return nil, 0, err
	}
	v, err := access.For(ctx, s.q(), c.Org, c.User)
	if err != nil {
		return nil, 0, err
	}
	arg := db.ListWorkRequestsParams{
		OrganizationID: c.Org.ID, ProjectID: p.ID, SeeAll: v.All, ViewerID: c.User, ViewerTeamIds: v.Teams(),
		Statuses: orEmpty(f.Statuses), Categories: orEmpty(f.Categories), Q: strings.TrimSpace(f.Q), LimitCount: f.Limit, OffsetCount: f.Offset,
	}
	rows, err := s.q().ListWorkRequests(ctx, arg)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.Request, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRequest(r))
	}
	total, err := s.q().CountWorkRequests(ctx, db.CountWorkRequestsParams{
		OrganizationID: arg.OrganizationID, ProjectID: arg.ProjectID, SeeAll: arg.SeeAll, ViewerID: arg.ViewerID, ViewerTeamIds: arg.ViewerTeamIds,
		Statuses: arg.Statuses, Categories: arg.Categories, Q: arg.Q,
	})
	return out, total, err
}

func orEmpty(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

func toRequest(r db.ListWorkRequestsRow) model.Request {
	out := model.Request{
		UUID: r.Uuid, Number: r.Number, Subject: r.Subject, ConversationStatus: r.ConversationStatus, Priority: r.Priority, ChannelType: r.ChannelType,
		Status:  model.ConfigItem{UUID: r.StatusUuid, Name: r.StatusName, Color: r.StatusColor, Category: &r.StatusCategory.String},
		Contact: model.NamedRef{UUID: r.ContactUuid, Name: r.ContactName}, CreatedAt: r.CreatedAt.Time, LastMessageAt: timePtr(r.LastMessageAt),
		Tasks: model.TaskProgress{Total: r.TasksTotal, Done: r.TasksDone, Cancelled: r.TasksCancelled},
	}
	if r.CategoryUuid.Valid {
		out.Category = &model.ConfigItem{UUID: r.CategoryUuid.Bytes, Name: r.CategoryName.String, Color: r.CategoryColor.String}
	}
	if r.CompanyUuid.Valid {
		out.Company = &model.NamedRef{UUID: r.CompanyUuid.Bytes, Name: r.CompanyName.String}
	}
	if r.AssigneeUuid.Valid {
		out.Assignee = &model.UserRef{UUID: r.AssigneeUuid.Bytes, Name: r.AssigneeName.String, Surname: r.AssigneeSurname.String}
	}
	if r.DepartmentUuid.Valid {
		out.Department = &model.DepartmentRef{UUID: r.DepartmentUuid.Bytes, Name: r.DepartmentName.String, Color: r.DepartmentColor.String}
	}
	return out
}

// conversation returns a conversation the caller sees in the inbox, with the
// project it belongs to; project is nil when there is none.
func (s *Requests) conversation(ctx context.Context, c Caller, id uuid.UUID) (conv db.Conversation, project *db.WorkProject, v access.Viewer, err error) {
	conv, err = s.q().GetConversationByUUID(ctx, db.GetConversationByUUIDParams{OrganizationID: c.Org.ID, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return conv, nil, v, model.ErrProjectRequestNotFound
	}
	if err != nil {
		return conv, nil, v, err
	}
	if v, err = access.For(ctx, s.q(), c.Org, c.User); err != nil {
		return conv, nil, v, err
	}
	seen, err := v.CanSee(ctx, s.q(), c.Org.ID, conv.ID)
	if err != nil {
		return conv, nil, v, err
	}
	if !seen {
		return conv, nil, v, model.ErrProjectRequestNotFound
	}
	r, err := s.q().GetWorkRequest(ctx, db.GetWorkRequestParams{OrganizationID: c.Org.ID, ConversationID: conv.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return conv, nil, v, nil
	}
	if err != nil {
		return conv, nil, v, err
	}
	p, err := s.q().GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: c.Org.ID, ID: r.ProjectID})
	return conv, &p, v, err
}

// Get says which project a conversation belongs to. One the caller does not
// see is not named.
func (s *Requests) Get(ctx context.Context, c Caller, id uuid.UUID) (model.RequestLink, error) {
	conv, p, v, err := s.conversation(ctx, c, id)
	if err != nil {
		return model.RequestLink{}, err
	}
	if p == nil {
		return s.waiting(ctx, c, conv)
	}
	sees, err := s.projects.check.Check(ctx, c.Org.ID, authz.User(c.User), authz.CanView, object(p.ID))
	if err != nil {
		return model.RequestLink{}, err
	}
	if !sees {
		return model.RequestLink{Hidden: true}, nil
	}
	rows, err := s.q().ListWorkRequests(ctx, db.ListWorkRequestsParams{
		OrganizationID: c.Org.ID, ProjectID: p.ID, ConversationID: int8Of(conv.ID), SeeAll: v.All, ViewerID: c.User, ViewerTeamIds: v.Teams(),
		Statuses: []uuid.UUID{}, Categories: []uuid.UUID{}, LimitCount: 1,
	})
	if err != nil {
		return model.RequestLink{}, err
	}
	if len(rows) == 0 { // moved or handed over meanwhile
		return model.RequestLink{}, model.ErrProjectRequestNotFound
	}
	r := toRequest(rows[0])
	out := model.RequestLink{Project: &model.ProjectRef{UUID: p.Uuid, Key: p.Key, Name: p.Name}, Request: &r}
	if c.Org.Has(rbac.PermTenantConversationsManage) && !p.ArchivedAt.Valid {
		out.CanEdit, err = s.projects.check.Check(ctx, c.Org.ID, authz.User(c.User), authz.CanEdit, object(p.ID))
	}
	return out, err
}

// Create opens a conversation for a customer that belongs to the project from
// the start. It is assigned to the caller.
func (s *Requests) Create(ctx context.Context, c Caller, project uuid.UUID, in model.RequestInput) (model.RequestLink, *model.RequestChange, error) {
	p, err := s.projects.load(ctx, c.Org.ID, c.User, project, authz.CanEdit)
	if err != nil {
		return model.RequestLink{}, nil, err
	}
	in.Subject = strings.TrimSpace(in.Subject)
	if n := utf8.RuneCountInString(in.Subject); n == 0 || n > maxRequestSubject {
		return model.RequestLink{}, nil, invalid("subject", "invalid", fmt.Sprintf("1-%d characters", maxRequestSubject))
	}
	_, err = s.q().GetContactByUUID(ctx, db.GetContactByUUIDParams{OrganizationID: c.Org.ID, Uuid: in.ContactUUID})
	if errors.Is(err, pgx.ErrNoRows) {
		err = invalid("contact_uuid", "not_found", "contact not found")
	}
	if err != nil {
		return model.RequestLink{}, nil, err
	}
	_, err = s.q().GetChannelInstanceByUUID(ctx, db.GetChannelInstanceByUUIDParams{OrganizationID: c.Org.ID, Uuid: in.InboxUUID})
	if errors.Is(err, pgx.ErrNoRows) {
		err = invalid("inbox_uuid", "not_found", "inbox not found")
	}
	if err != nil {
		return model.RequestLink{}, nil, err
	}
	change := requestChange("created", p)
	conv, err := s.inbox.Create(ctx, c.Org.ID, s.actor(ctx, c), convusecase.CreateInput{
		Contact: in.ContactUUID, Inbox: in.InboxUUID, Subject: in.Subject,
		After: func(ctx context.Context, tx *convrepository.Tx, conv db.Conversation) error {
			cur, err := s.lock(ctx, tx.Q, c.Org.ID, p.ID)
			if err != nil {
				return err
			}
			if err := setRequestProject(ctx, tx.Q, c.User, conv, cur, in.CategoryUUID); err != nil {
				return err
			}
			return s.write(ctx, tx.Q, c, conv, events.WorkRequestCreated, change)
		},
	})
	if errors.Is(err, convusecase.ErrChannelClosed) {
		err = invalid("inbox_uuid", "inactive", "the inbox is not active")
	}
	if err != nil {
		return model.RequestLink{}, nil, err
	}
	out, err := s.Get(ctx, c, conv.Uuid)
	return out, change, err
}

// Link makes a conversation a request of a project, or moves it there from
// another one the caller may edit as well.
func (s *Requests) Link(ctx context.Context, c Caller, id uuid.UUID, in model.RequestLinkInput) (model.RequestLink, *model.RequestChange, error) {
	conv, old, _, err := s.conversation(ctx, c, id)
	if err != nil {
		return model.RequestLink{}, nil, err
	}
	p, err := s.projects.load(ctx, c.Org.ID, c.User, in.ProjectUUID, authz.CanEdit)
	if err != nil {
		return model.RequestLink{}, nil, err
	}
	change, event := requestChange("linked", p), events.WorkRequestCreated
	if old != nil {
		if err := s.projects.allow(ctx, c.Org.ID, c.User, old.ID, authz.CanEdit); err != nil {
			if errors.Is(err, model.ErrProjectNotFound) {
				err = model.ErrRequestLinked
			}
			return model.RequestLink{}, nil, err
		}
		if old.ID == p.ID {
			out, err := s.Get(ctx, c, id)
			return out, nil, err
		}
		change.Payload["previous_project_uuid"], event = old.Uuid.String(), events.WorkRequestUpdated
	}
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := s.lockConversation(ctx, q, conv); err != nil {
			return err
		}
		ids := []int64{p.ID}
		if old != nil {
			ids = append(ids, old.ID)
			slices.Sort(ids) // one order for all, so two moves do not wait for each other
		}
		if err := q.LockWorkConfigShared(ctx, c.Org.ID); err != nil {
			return err
		}
		for _, id := range ids {
			cur, err := lockOpen(ctx, q, c.Org.ID, id)
			if err != nil {
				return err
			}
			if id == p.ID {
				p = cur
			}
		}
		if err := s.unchanged(ctx, q, conv, old); err != nil {
			return err
		}
		w, err := q.GetWorkWaitingRequest(ctx, db.GetWorkWaitingRequestParams{OrganizationID: c.Org.ID, ConversationID: conv.ID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && w.ProjectID == p.ID { // out of the waiting box (TMS-50)
			change.Action, change.Payload["reason"] = "approved", w.Reason
		}
		if err := setRequestProject(ctx, q, c.User, conv, p, in.CategoryUUID); err != nil {
			return err
		}
		return s.write(ctx, q, c, conv, event, change, "project")
	})
	if err != nil {
		return model.RequestLink{}, nil, err
	}
	out, err := s.Get(ctx, c, id)
	return out, change, err
}

// Update sets the status and category of a request. The conversation follows
// a status of another category, by the rules of the inbox.
func (s *Requests) Update(ctx context.Context, c Caller, id uuid.UUID, in model.RequestPatch) (model.RequestLink, *model.RequestChange, error) {
	conv, p, v, err := s.editable(ctx, c, id)
	if err != nil {
		return model.RequestLink{}, nil, err
	}
	update := convusecase.UpdateInput{OrganizationID: c.Org.ID, ConversationUUID: id, Actor: s.actor(ctx, c)}
	if in.StatusUUID != nil {
		it, err := requestItem(ctx, s.q(), p, model.ConfigRequestStatus, "status_uuid", *in.StatusUUID)
		if err != nil {
			return model.RequestLink{}, nil, err
		}
		if requestState(conv.Status) != it.Category.String {
			update.Status = &it.Category.String
		}
	}
	change := requestChange("updated", p)
	changed := []string{}
	update.After = func(ctx context.Context, tx *convrepository.Tx, conv db.Conversation) error {
		cur, err := s.lock(ctx, tx.Q, c.Org.ID, p.ID)
		if err != nil {
			return err
		}
		r, err := tx.Q.GetWorkRequest(ctx, db.GetWorkRequestParams{OrganizationID: c.Org.ID, ConversationID: conv.ID})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && r.ProjectID != p.ID {
			return model.ErrRequestChanged
		}
		if err != nil {
			return err
		}
		next := r
		if in.StatusUUID != nil {
			it, err := requestItem(ctx, tx.Q, cur, model.ConfigRequestStatus, "status_uuid", *in.StatusUUID)
			if err != nil {
				return err
			}
			if requestState(conv.Status) != it.Category.String {
				return model.ErrRequestChanged
			}
			if next.StatusID = int8Of(it.ID); next.StatusID != r.StatusID || update.Status != nil {
				changed = append(changed, "status")
			}
		}
		if in.CategoryUUID.Set {
			if next.CategoryID, err = requestCategory(ctx, tx.Q, cur, in.CategoryUUID.Value); err != nil {
				return err
			}
			if next.CategoryID != r.CategoryID {
				changed = append(changed, "category")
			}
		}
		if len(changed) == 0 {
			return nil
		}
		if err := tx.Q.UpdateWorkRequest(ctx, db.UpdateWorkRequestParams{
			OrganizationID: c.Org.ID, ConversationID: conv.ID, StatusID: next.StatusID, CategoryID: next.CategoryID,
		}); err != nil {
			return err
		}
		change.Payload["changed_fields"] = changed
		return s.write(ctx, tx.Q, c, conv, events.WorkRequestUpdated, change, changed...)
	}
	_, err = s.inbox.Update(access.WithViewer(ctx, v), update)
	switch {
	case errors.Is(err, convusecase.ErrInvalid): // the inbox does not let it be resolved yet
		err = invalid("status_uuid", "refused", err.Error())
	case errors.Is(err, convusecase.ErrNotFound):
		err = model.ErrProjectRequestNotFound
	}
	if err != nil {
		return model.RequestLink{}, nil, err
	}
	if len(changed) == 0 {
		change = nil
	}
	out, err := s.Get(ctx, c, id)
	return out, change, err
}

// Unlink takes a conversation out of its project. The conversation stays.
func (s *Requests) Unlink(ctx context.Context, c Caller, id uuid.UUID) (*model.RequestChange, error) {
	conv, p, _, err := s.editable(ctx, c, id)
	if err != nil {
		return nil, err
	}
	change := requestChange("unlinked", p)
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := s.lockConversation(ctx, q, conv); err != nil {
			return err
		}
		if _, err := s.lock(ctx, q, c.Org.ID, p.ID); err != nil {
			return err
		}
		if err := s.unchanged(ctx, q, conv, &p); err != nil {
			return err
		}
		if _, err := q.DeleteWorkRequest(ctx, db.DeleteWorkRequestParams{OrganizationID: c.Org.ID, ConversationID: conv.ID}); err != nil {
			return err
		}
		return s.write(ctx, q, c, conv, events.WorkRequestRemoved, change)
	})
	if err != nil {
		return nil, err
	}
	return change, nil
}

// editable returns a request whose project the caller may edit.
func (s *Requests) editable(ctx context.Context, c Caller, id uuid.UUID) (db.Conversation, db.WorkProject, access.Viewer, error) {
	conv, p, v, err := s.conversation(ctx, c, id)
	if err == nil && p == nil {
		err = model.ErrProjectRequestNotFound
	}
	if err != nil {
		return conv, db.WorkProject{}, v, err
	}
	err = s.projects.allow(ctx, c.Org.ID, c.User, p.ID, authz.CanEdit)
	if errors.Is(err, model.ErrProjectNotFound) {
		err = model.ErrProjectRequestNotFound
	}
	return conv, *p, v, err
}

// lock keeps the project and the sets it uses as they are. The conversation
// is locked before.
func (s *Requests) lock(ctx context.Context, q *db.Queries, org, project int64) (db.WorkProject, error) {
	if err := q.LockWorkConfigShared(ctx, org); err != nil {
		return db.WorkProject{}, err
	}
	return lockOpen(ctx, q, org, project)
}

func (s *Requests) lockConversation(ctx context.Context, q *db.Queries, conv db.Conversation) error {
	cur, err := q.LockConversation(ctx, db.LockConversationParams{OrganizationID: conv.OrganizationID, ID: conv.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrProjectRequestNotFound
	}
	if err == nil && cur.MergedIntoID.Valid {
		err = model.ErrRequestMerged
	}
	return err
}

// unchanged is nil while the conversation belongs to the project the
// permission was checked on.
func (s *Requests) unchanged(ctx context.Context, q *db.Queries, conv db.Conversation, project *db.WorkProject) error {
	r, err := q.GetWorkRequest(ctx, db.GetWorkRequestParams{OrganizationID: conv.OrganizationID, ConversationID: conv.ID})
	none := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !none {
		return err
	}
	if none != (project == nil) || project != nil && r.ProjectID != project.ID {
		return model.ErrRequestChanged
	}
	return nil
}

func (s *Requests) actor(ctx context.Context, c Caller) convusecase.Actor {
	return s.inbox.Named(ctx, convusecase.Actor{ID: c.User, UUID: c.UserUUID})
}

// write adds the event and then the audit record.
func (s *Requests) write(ctx context.Context, q *db.Queries, c Caller, conv db.Conversation, event string, change *model.RequestChange, changed ...string) error {
	ev, err := events.NewDomain(event, c.Org.ID, events.WorkPayload{EntityUUID: conv.Uuid, ChangedFields: changed})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_request", &conv.ID, &conv.Uuid).WithActor(c.User)); err != nil {
		return err
	}
	return audit.Append(ctx, q, c.Org.ID, audit.Entry{
		Actor: audit.User(c.User), Action: model.RequestResource + "." + change.Action, Resource: model.RequestResource,
		ResourceUUID: conv.Uuid, Payload: change.Payload,
	})
}

func requestChange(action string, p db.WorkProject) *model.RequestChange {
	return &model.RequestChange{Action: action, Payload: map[string]any{"project_uuid": p.Uuid.String()}}
}

func setRequestProject(ctx context.Context, q *db.Queries, user int64, conv db.Conversation, p db.WorkProject, category *uuid.UUID) error {
	id, err := requestCategory(ctx, q, p, category)
	if err != nil {
		return err
	}
	if err := q.SetWorkRequestProject(ctx, db.SetWorkRequestProjectParams{
		OrganizationID: p.OrganizationID, ConversationID: conv.ID, ProjectID: p.ID, CategoryID: id,
		LinkedBy: pgtype.Int8{Int64: user, Valid: user > 0}, // 0: a customer in the portal
	}); err != nil {
		return err
	}
	_, err = q.DeleteWorkWaitingRequest(ctx, db.DeleteWorkWaitingRequestParams{OrganizationID: p.OrganizationID, ConversationID: conv.ID})
	return err
}

func requestCategory(ctx context.Context, q *db.Queries, p db.WorkProject, id *uuid.UUID) (pgtype.Int8, error) {
	if id == nil {
		return pgtype.Int8{}, nil
	}
	it, err := requestItem(ctx, q, p, model.ConfigRequestCategory, "category_uuid", *id)
	return pgtype.Int8{Int64: it.ID, Valid: err == nil}, err
}

// requestItem finds an item of the set that counts for the project.
func requestItem(ctx context.Context, q *db.Queries, p db.WorkProject, kind, field string, id uuid.UUID) (db.WorkConfigItem, error) {
	sets, rows, err := effectiveSets(ctx, q, p.OrganizationID, int8Of(p.OwnerDepartmentID), int8Of(p.ID))
	if err != nil {
		return db.WorkConfigItem{}, err
	}
	items := itemsOf(sets, rows, kind)
	i := slices.IndexFunc(items, func(it db.WorkConfigItem) bool { return it.Uuid == id })
	if i < 0 {
		return db.WorkConfigItem{}, invalid(field, "not_found", "not in the settings of the project")
	}
	return items[i], nil
}

// requestState is the category of the request statuses that fit the state of
// a conversation, as work_request_status() in the database has it.
func requestState(conversation string) string {
	switch conversation {
	case convmodel.StatusOpen:
		return model.CategoryOpen
	case convmodel.StatusPending, convmodel.StatusSnoozed:
		return model.CategoryPending
	default:
		return model.CategoryResolved
	}
}
