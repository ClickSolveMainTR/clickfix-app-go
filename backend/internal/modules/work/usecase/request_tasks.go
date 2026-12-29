package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/access"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// The tasks of a request (TMS-51). The link shows a task or a conversation to
// nobody new, and finished tasks do not resolve the request: that is up to the
// agent who talks to the customer.

// Tasks returns the tasks of a request the caller sees, and where the next one
// is opened.
func (s *Requests) Tasks(ctx context.Context, c Caller, id uuid.UUID) (model.RequestTasks, error) {
	conv, p, _, err := s.conversation(ctx, c, id)
	if err == nil && p == nil {
		err = model.ErrProjectRequestNotFound
	}
	if err != nil {
		return model.RequestTasks{}, err
	}
	may := func(relation string, project int64) (bool, error) {
		return s.projects.check.Check(ctx, c.Org.ID, authz.User(c.User), relation, object(project))
	}
	if sees, err := may(authz.CanView, p.ID); err != nil {
		return model.RequestTasks{}, err
	} else if !sees {
		return model.RequestTasks{}, model.ErrProjectRequestNotFound
	}
	rows, err := s.q().ListWorkRequestTasks(ctx, db.ListWorkRequestTasksParams{OrganizationID: c.Org.ID, ConversationID: conv.ID})
	if err != nil {
		return model.RequestTasks{}, err
	}
	out := model.RequestTasks{Items: []model.RequestTask{}, Progress: model.TaskProgress{Total: int64(len(rows))}}
	for _, r := range rows {
		switch r.StatusCategory.String {
		case model.CategoryDone:
			out.Progress.Done++
		case model.CategoryCancelled:
			out.Progress.Cancelled++
		}
		seen, err := seesAny(ctx, s.projects.check, c.Org.ID, c.User, object(r.ProjectID), authz.Object{Type: authz.TypeTask, ID: r.ID})
		if err != nil {
			return model.RequestTasks{}, err
		}
		if !seen {
			continue
		}
		out.Items = append(out.Items, model.RequestTask{
			TaskLink: model.TaskLink{
				TaskRef: model.TaskRef{UUID: r.Uuid, Code: taskCode(r.ProjectKey, r.Number), Title: r.Title},
				Status:  model.ConfigItem{UUID: r.StatusUuid, Name: r.StatusName, Color: r.StatusColor, Category: &r.StatusCategory.String},
			},
			Project: model.ProjectRef{UUID: r.ProjectUuid, Key: r.ProjectKey, Name: r.ProjectName},
		})
	}
	if !c.Org.Has(rbac.PermTenantConversationsManage) || p.ArchivedAt.Valid {
		return out, nil
	}
	if edits, err := may(authz.CanEdit, p.ID); err != nil || !edits {
		return out, err
	}
	target, project, err := s.target(ctx, conv, *p)
	if err != nil {
		return model.RequestTasks{}, err
	}
	allowed, err := may(authz.CanEdit, project)
	if err != nil {
		return model.RequestTasks{}, err
	}
	if !allowed {
		target.Project = nil
	}
	out.Target = &target
	return out, nil
}

// target applies the rules of the project of a request: its category counts
// before the department of the conversation.
func (s *Requests) target(ctx context.Context, conv db.Conversation, p db.WorkProject) (model.RequestTarget, int64, error) {
	r, err := s.q().GetWorkRequest(ctx, db.GetWorkRequestParams{OrganizationID: p.OrganizationID, ConversationID: conv.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.RequestTarget{}, 0, model.ErrRequestChanged
	}
	if err != nil {
		return model.RequestTarget{}, 0, err
	}
	t, err := s.q().FindWorkRequestTarget(ctx, db.FindWorkRequestTargetParams{
		OrganizationID: p.OrganizationID, ProjectID: p.ID, CategoryID: r.CategoryID, DepartmentID: conv.DepartmentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.RequestTarget{Project: &model.ProjectRef{UUID: p.Uuid, Key: p.Key, Name: p.Name}, By: model.TargetByRequest}, p.ID, nil
	}
	by := model.TargetByDepartment
	if t.ByCategory {
		by = model.TargetByCategory
	}
	return model.RequestTarget{Project: &model.ProjectRef{UUID: t.Uuid, Key: t.Key, Name: t.Name}, By: by}, t.ID, err
}

// OpenTask opens a task for a request, in any project the caller may edit.
func (s *Requests) OpenTask(ctx context.Context, c Caller, id uuid.UUID, in model.RequestTaskInput) (model.TaskDetail, *model.RequestChange, error) {
	conv, p, err := s.active(ctx, c, id)
	if err != nil {
		return model.TaskDetail{}, nil, err
	}
	change := requestChange("task_opened", p)
	out, err := NewTasks(s.projects).create(ctx, c.Org.ID, c.User, in.ProjectUUID, in.TaskInput, taskOrigin{
		lock: func(q *db.Queries) error { return s.hold(ctx, q, conv, p) },
		save: func(q *db.Queries, t db.WorkTask, record map[string]any) error {
			if _, err := q.AddWorkRequestTask(ctx, db.AddWorkRequestTaskParams{OrganizationID: c.Org.ID, ConversationID: conv.ID, TaskID: t.ID}); err != nil {
				return err
			}
			record["request_uuid"], change.Payload["task_uuid"] = conv.Uuid.String(), t.Uuid.String()
			return s.write(ctx, q, c, conv, events.WorkRequestUpdated, change, "tasks")
		},
	})
	if err != nil {
		return model.TaskDetail{}, nil, err
	}
	return out, change, nil
}

// AddTask links a task that is there already. Seeing it is enough: the task
// itself does not change.
func (s *Requests) AddTask(ctx context.Context, c Caller, id, task uuid.UUID) (model.RequestTasks, *model.RequestChange, error) {
	return s.changeTask(ctx, c, id, task, "task_linked", func(q *db.Queries, conv, t int64) (int64, error) {
		return q.AddWorkRequestTask(ctx, db.AddWorkRequestTaskParams{OrganizationID: c.Org.ID, ConversationID: conv, TaskID: t})
	})
}

// RemoveTask ends the link; the task stays.
func (s *Requests) RemoveTask(ctx context.Context, c Caller, id, task uuid.UUID) (model.RequestTasks, *model.RequestChange, error) {
	return s.changeTask(ctx, c, id, task, "task_unlinked", func(q *db.Queries, conv, t int64) (int64, error) {
		return q.DeleteWorkRequestTask(ctx, db.DeleteWorkRequestTaskParams{OrganizationID: c.Org.ID, ConversationID: conv, TaskID: t})
	})
}

// changeTask runs fn on a request the caller may change and a task they see.
// The change is nil when fn changed nothing.
func (s *Requests) changeTask(ctx context.Context, c Caller, id, task uuid.UUID, action string, fn func(q *db.Queries, conv, task int64) (int64, error)) (model.RequestTasks, *model.RequestChange, error) {
	conv, p, err := s.active(ctx, c, id)
	if err != nil {
		return model.RequestTasks{}, nil, err
	}
	t, err := NewTasks(s.projects).load(ctx, c.Org.ID, c.User, task, authz.CanView)
	if err != nil {
		return model.RequestTasks{}, nil, err
	}
	var change *model.RequestChange
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := s.hold(ctx, q, conv, p); err != nil {
			return err
		}
		if n, err := fn(q, conv.ID, t.ID); err != nil || n == 0 {
			return err
		}
		if err := enqueueTask(ctx, q, events.WorkTaskUpdated, c.Org.ID, c.User, t.ID, t.Uuid, "requests"); err != nil {
			return err
		}
		change = requestChange(action, p)
		change.Payload["task_uuid"] = t.Uuid.String()
		return s.write(ctx, q, c, conv, events.WorkRequestUpdated, change, "tasks")
	})
	if err != nil {
		return model.RequestTasks{}, nil, err
	}
	out, err := s.Tasks(ctx, c, id)
	return out, change, err
}

// active is editable for a request whose project is not archived.
func (s *Requests) active(ctx context.Context, c Caller, id uuid.UUID) (db.Conversation, db.WorkProject, error) {
	conv, p, _, err := s.editable(ctx, c, id)
	if err == nil && p.ArchivedAt.Valid {
		err = model.ErrArchived
	}
	return conv, p, err
}

// hold keeps the conversation a request of the project until the end.
func (s *Requests) hold(ctx context.Context, q *db.Queries, conv db.Conversation, p db.WorkProject) error {
	if err := s.lockConversation(ctx, q, conv); err != nil {
		return err
	}
	return s.unchanged(ctx, q, conv, &p)
}

// OfTask returns the requests of a task the caller sees: those whose project
// and conversation they see.
func (s *Requests) OfTask(ctx context.Context, c Caller, task uuid.UUID) (model.TaskRequests, error) {
	t, err := NewTasks(s.projects).load(ctx, c.Org.ID, c.User, task, authz.CanView)
	if err != nil {
		return model.TaskRequests{}, err
	}
	v, err := access.For(ctx, s.q(), c.Org, c.User)
	if err != nil {
		return model.TaskRequests{}, err
	}
	rows, err := s.q().ListWorkTaskRequests(ctx, db.ListWorkTaskRequestsParams{
		OrganizationID: c.Org.ID, TaskID: t.ID, SeeAll: v.All, ViewerID: c.User, ViewerTeamIds: v.Teams(),
	})
	if err != nil {
		return model.TaskRequests{}, err
	}
	out := model.TaskRequests{Items: []model.TaskRequest{}}
	for _, r := range rows {
		seen := r.Seen
		if seen {
			if seen, err = seesAny(ctx, s.projects.check, c.Org.ID, c.User, object(r.ProjectID)); err != nil {
				return model.TaskRequests{}, err
			}
		}
		if !seen {
			out.Hidden++
			continue
		}
		out.Items = append(out.Items, model.TaskRequest{
			UUID: r.Uuid, Number: r.Number, Subject: r.Subject,
			Status:  model.ConfigItem{UUID: r.StatusUuid, Name: r.StatusName, Color: r.StatusColor, Category: &r.StatusCategory.String},
			Project: model.ProjectRef{UUID: r.ProjectUuid, Key: r.ProjectKey, Name: r.ProjectName},
		})
	}
	return out, nil
}

// Rules returns where tasks from the requests of a project are opened.
func (s *Requests) Rules(ctx context.Context, org, user int64, project uuid.UUID) ([]model.RequestRule, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().ListWorkRequestTargets(ctx, db.ListWorkRequestTargetsParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]model.RequestRule, 0, len(rows))
	for _, r := range rows {
		rule := model.RequestRule{}
		if r.CategoryUuid.Valid {
			rule.Category = &model.ConfigItem{UUID: r.CategoryUuid.Bytes, Name: r.CategoryName.String, Color: r.CategoryColor.String}
		} else {
			rule.Department = &model.DepartmentRef{UUID: r.DepartmentUuid.Bytes, Name: r.DepartmentName.String, Color: r.DepartmentColor.String}
		}
		sees, err := seesAny(ctx, s.projects.check, org, user, object(r.TargetProjectID))
		if err != nil {
			return nil, err
		}
		if sees {
			rule.Project, rule.Archived = &model.ProjectRef{UUID: r.TargetUuid, Key: r.TargetKey, Name: r.TargetName}, r.Archived
		}
		out = append(out, rule)
	}
	return out, nil
}

// SetRule sets or removes one rule. The payload is nil when there was none to
// remove. A rule gives nobody access to the project it names: an agent who may
// not open tasks there picks another one.
func (s *Requests) SetRule(ctx context.Context, org, user int64, project uuid.UUID, in model.RequestRuleInput) ([]model.RequestRule, map[string]any, error) {
	if (in.CategoryUUID == nil) == (in.DepartmentUUID == nil) {
		return nil, nil, invalid("category_uuid", "invalid", "a category or a department")
	}
	p, err := s.projects.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return nil, nil, err
	}
	payload := map[string]any{}
	var target db.WorkProject
	if in.ProjectUUID != nil {
		target, err = s.projects.load(ctx, org, user, *in.ProjectUUID, authz.CanView)
		if errors.Is(err, model.ErrProjectNotFound) {
			err = invalid("project_uuid", "not_found", "project not found")
		}
		if err == nil && target.ArchivedAt.Valid {
			err = invalid("project_uuid", "archived", "the project is archived")
		}
		if err != nil {
			return nil, nil, err
		}
		payload["target_project_uuid"] = target.Uuid.String()
	}
	var department pgtype.Int8
	if in.DepartmentUUID != nil {
		d, err := s.q().GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: *in.DepartmentUUID})
		if errors.Is(err, pgx.ErrNoRows) {
			err = invalid("department_uuid", "not_found", "department not found")
		}
		if err != nil {
			return nil, nil, err
		}
		department, payload["department_uuid"] = int8Of(d.ID), d.Uuid.String()
	} else {
		payload["category_uuid"] = in.CategoryUUID.String()
	}
	changed := false
	entry := func() []audit.Entry {
		return []audit.Entry{{Actor: audit.User(user), Action: model.Resource + ".request_target_set", Resource: model.Resource, ResourceUUID: p.Uuid, Payload: payload}}
	}
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := q.LockWorkConfigShared(ctx, org); err != nil {
			return err
		}
		return s.projects.changeIn(ctx, q, org, user, p.ID, entry, func(q *db.Queries, cur db.WorkProject) (string, []string, error) {
			category, err := requestCategory(ctx, q, cur, in.CategoryUUID)
			if err != nil {
				return "", nil, err
			}
			n, err := q.DeleteWorkRequestTarget(ctx, db.DeleteWorkRequestTargetParams{OrganizationID: org, ProjectID: cur.ID, CategoryID: category, DepartmentID: department})
			if err != nil {
				return "", nil, err
			}
			if in.ProjectUUID != nil {
				if err := q.AddWorkRequestTarget(ctx, db.AddWorkRequestTargetParams{
					OrganizationID: org, ProjectID: cur.ID, CategoryID: category, DepartmentID: department, TargetProjectID: target.ID,
				}); err != nil {
					return "", nil, err
				}
			} else if n == 0 {
				return "", nil, nil
			}
			changed = true
			return events.WorkProjectUpdated, []string{"request_targets"}, nil
		})
	})
	if err != nil {
		return nil, nil, err
	}
	if !changed {
		payload = nil
	}
	out, err := s.Rules(ctx, org, user, project)
	return out, payload, err
}
