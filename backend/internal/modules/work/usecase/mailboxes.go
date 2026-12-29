package usecase

import (
	"context"
	"errors"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// MailAddresses tells the address customers write to for an e-mail inbox.
type MailAddresses interface {
	EmailAddress(ctx context.Context, org, instance int64) (string, error)
}

// Mailboxes gives e-mail inboxes to projects and departments (TMS-48). The
// routes ask for the permission to manage channels; giving an inbox to a
// project, or taking it away, also needs can_edit_settings there.
type Mailboxes struct {
	projects  *Projects
	addresses MailAddresses
}

// NewMailboxes builds the use case.
func NewMailboxes(projects *Projects, addresses MailAddresses) *Mailboxes {
	return &Mailboxes{projects: projects, addresses: addresses}
}

// List returns the inboxes of a project the user sees.
func (s *Mailboxes) List(ctx context.Context, org, user int64, project uuid.UUID) ([]model.ProjectMailbox, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return nil, err
	}
	rows, err := s.projects.q.ListWorkProjectMailboxes(ctx, db.ListWorkProjectMailboxesParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]model.ProjectMailbox, 0, len(rows))
	for _, r := range rows {
		address, err := s.addresses.EmailAddress(ctx, org, r.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, model.ProjectMailbox{UUID: r.Uuid, Name: r.Name, Address: address, Status: r.Status})
	}
	return out, nil
}

// Get says where the mail of an inbox goes. A project the user does not see is
// not named.
func (s *Mailboxes) Get(ctx context.Context, org, user int64, id uuid.UUID) (model.Mailbox, error) {
	inst, err := s.channel(ctx, org, id)
	if err != nil {
		return model.Mailbox{}, err
	}
	cur, err := mailbox(ctx, s.projects.q, org, inst)
	if err != nil {
		return model.Mailbox{}, err
	}
	var out model.Mailbox
	if cur.DepartmentID.Valid {
		out.Department = &model.DepartmentRef{UUID: cur.DepartmentUuid.Bytes, Name: cur.DepartmentName.String, Color: cur.DepartmentColor.String}
	}
	if cur.ProjectID.Valid {
		sees, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanView, object(cur.ProjectID.Int64))
		if err != nil {
			return model.Mailbox{}, err
		}
		if out.Hidden = !sees; sees {
			out.Project = &model.ProjectRef{UUID: cur.ProjectUuid.Bytes, Key: cur.ProjectKey.String, Name: cur.ProjectName.String}
		}
	}
	return out, nil
}

// Set says where new conversations of the inbox go from now on. Those that are
// there already stay where they are. The change is nil when nothing changed.
func (s *Mailboxes) Set(ctx context.Context, org, user int64, id uuid.UUID, in model.MailboxInput) (model.Mailbox, *model.MailboxChange, error) {
	if in.ProjectUUID != nil && in.DepartmentUUID != nil {
		return model.Mailbox{}, nil, invalid("department_uuid", "invalid", "a project or a department, not both")
	}
	inst, err := s.channel(ctx, org, id)
	if err != nil {
		return model.Mailbox{}, nil, err
	}
	var project, department pgtype.Int8
	payload := map[string]any{}
	if in.ProjectUUID != nil {
		p, err := s.projects.load(ctx, org, user, *in.ProjectUUID, authz.CanEditSettings)
		if err != nil {
			return model.Mailbox{}, nil, err
		}
		project, payload["project_uuid"] = int8Of(p.ID), p.Uuid.String()
	}
	if in.DepartmentUUID != nil {
		d, err := s.projects.q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: *in.DepartmentUUID})
		if errors.Is(err, pgx.ErrNoRows) {
			err = invalid("department_uuid", "not_found", "department not found")
		}
		if err != nil {
			return model.Mailbox{}, nil, err
		}
		department, payload["department_uuid"] = int8Of(d.ID), d.Uuid.String()
	}
	old, err := mailbox(ctx, s.projects.q, org, inst)
	if err != nil {
		return model.Mailbox{}, nil, err
	}
	if old.ProjectID.Valid && old.ProjectID != project {
		err := s.projects.allow(ctx, org, user, old.ProjectID.Int64, authz.CanEditSettings)
		if errors.Is(err, model.ErrProjectNotFound) {
			err = model.ErrMailboxLinked
		}
		if err != nil {
			return model.Mailbox{}, nil, err
		}
		payload["previous_project_uuid"] = uuid.UUID(old.ProjectUuid.Bytes).String()
	}
	if old.DepartmentID.Valid && old.DepartmentID != department {
		payload["previous_department_uuid"] = uuid.UUID(old.DepartmentUuid.Bytes).String()
	}
	if old.ProjectID == project && old.DepartmentID == department {
		out, err := s.Get(ctx, org, user, id)
		return out, nil, err
	}
	change := &model.MailboxChange{Action: "routed", Payload: payload}
	if !project.Valid && !department.Valid {
		change.Action = "cleared"
	}
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		_, err := q.LockWorkMailboxChannel(ctx, db.LockWorkMailboxChannelParams{OrganizationID: org, ID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrMailboxNotFound
		}
		if err != nil {
			return err
		}
		cur, err := mailbox(ctx, q, org, inst)
		if err != nil {
			return err
		}
		if cur.ProjectID != old.ProjectID || cur.DepartmentID != old.DepartmentID {
			return model.ErrMailboxChanged
		}
		ids := []int64{}
		for _, p := range []pgtype.Int8{old.ProjectID, project} {
			if p.Valid {
				ids = append(ids, p.Int64)
			}
		}
		slices.Sort(ids) // one order for all, so two changes do not wait for each other
		projects := []db.WorkProject{}
		for _, id := range ids {
			p, err := lockOpen(ctx, q, org, id)
			if errors.Is(err, model.ErrArchived) && id != project.Int64 {
				err = nil // an archived project may lose its inbox
			}
			if err != nil {
				return err
			}
			projects = append(projects, p)
		}
		if change.Action == "cleared" {
			err = q.DeleteWorkMailbox(ctx, db.DeleteWorkMailboxParams{OrganizationID: org, ChannelInstanceID: inst})
		} else {
			err = q.SetWorkMailbox(ctx, db.SetWorkMailboxParams{OrganizationID: org, ChannelInstanceID: inst, ProjectID: project, DepartmentID: department})
		}
		if err != nil {
			return err
		}
		for _, p := range projects {
			if err := q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID}); err != nil {
				return err
			}
			if err := enqueue(ctx, q, events.WorkProjectUpdated, org, user, p, "mailboxes"); err != nil {
				return err
			}
		}
		return audit.Append(ctx, q, org, audit.Entry{
			Actor: audit.User(user), Action: model.MailboxResource + "." + change.Action, Resource: model.MailboxResource, ResourceUUID: id, Payload: payload,
		})
	})
	if err != nil {
		return model.Mailbox{}, nil, err
	}
	out, err := s.Get(ctx, org, user, id)
	return out, change, err
}

// channel returns the id of an e-mail inbox.
func (s *Mailboxes) channel(ctx context.Context, org int64, id uuid.UUID) (int64, error) {
	c, err := s.projects.q.GetChannelInstanceByUUID(ctx, db.GetChannelInstanceByUUIDParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && c.ChannelType != channels.TypeEmail {
		return 0, model.ErrMailboxNotFound
	}
	return c.ID, err
}

// mailbox is the zero value when the mail just goes to the inbox.
func mailbox(ctx context.Context, q *db.Queries, org, inst int64) (db.GetWorkMailboxRow, error) {
	r, err := q.GetWorkMailbox(ctx, db.GetWorkMailboxParams{OrganizationID: org, ChannelInstanceID: inst})
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return r, err
}

// MailboxRouter puts conversations that an e-mail opens where their inbox says.
type MailboxRouter struct{ module *Service }

// NewMailboxRouter builds the router.
func NewMailboxRouter(module *Service) *MailboxRouter { return &MailboxRouter{module: module} }

// ConversationOpened runs in the transaction that stores the first message, so
// the request exists as soon as the conversation does. Mail is never lost over
// it: with the module off, or when the project was archived, the conversation
// is just in the inbox. Mail from somebody the project did not invite, or whose
// sender is not proven (TMS-49), waits until the team decides (TMS-50).
func (s *MailboxRouter) ConversationOpened(ctx context.Context, q *db.Queries, inst channels.Instance, conv db.Conversation, first channels.InboundMessage) error {
	if inst.Type != channels.TypeEmail {
		return nil
	}
	org := inst.OrganizationID
	m, err := mailbox(ctx, q, org, inst.ID)
	if err != nil || !m.ProjectID.Valid && !m.DepartmentID.Valid {
		return err
	}
	if err := s.module.Gate(ctx, org); errors.Is(err, entitlement.ErrDenied) {
		return nil
	} else if err != nil {
		return err
	}
	if m.DepartmentID.Valid {
		_, err := q.SetConversationDepartment(ctx, db.SetConversationDepartmentParams{
			OrganizationID: org, ID: conv.ID, DepartmentID: m.DepartmentID, DepartmentSource: pgtype.Text{String: "rule", Valid: true},
		})
		return err
	}
	if err := q.LockWorkConfigShared(ctx, org); err != nil {
		return err
	}
	p, err := lockOpen(ctx, q, org, m.ProjectID.Int64)
	if errors.Is(err, model.ErrArchived) || errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	reason, err := waitingReason(ctx, q, p, first.From)
	if err != nil {
		return err
	}
	if reason != "" {
		return putWaiting(ctx, q, inst.UUID, conv, p, reason)
	}
	if err := setRequestProject(ctx, q, 0, conv, p, nil); err != nil {
		return err
	}
	ev, err := events.NewDomain(events.WorkRequestCreated, org, events.WorkPayload{EntityUUID: conv.Uuid})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_request", &conv.ID, &conv.Uuid)); err != nil {
		return err
	}
	return audit.Append(ctx, q, org, audit.Entry{
		Actor: audit.System(), Action: model.RequestResource + ".received", Resource: model.RequestResource, ResourceUUID: conv.Uuid,
		Payload: map[string]any{"project_uuid": p.Uuid.String(), "inbox_uuid": inst.UUID.String()},
	})
}
