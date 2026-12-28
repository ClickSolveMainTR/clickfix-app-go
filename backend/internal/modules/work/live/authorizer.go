// Package live authorizes Centrifugo channel subscriptions for the work
// management module (TMS-16).
package live

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// UserLookup resolves a user UUID to its internal user record.
// *db.Queries satisfies this interface.
type UserLookup interface {
	GetUserByUUID(ctx context.Context, argUuid uuid.UUID) (db.User, error)
}

// Gate checks whether the work module is enabled for an organization.
// *usecase.Service satisfies this interface.
type Gate interface {
	Gate(ctx context.Context, orgID int64) error
}

// ProjectResolver resolves a project UUID in an organization to its internal ID.
type ProjectResolver interface {
	ProjectID(ctx context.Context, orgID int64, project uuid.UUID) (int64, bool, error)
}

// DBProjectResolver resolves projects from the work_projects table.
type DBProjectResolver struct {
	Queries *db.Queries
}

// ProjectID implements ProjectResolver.
func (r DBProjectResolver) ProjectID(ctx context.Context, orgID int64, project uuid.UUID) (int64, bool, error) {
	if r.Queries == nil {
		return 0, false, nil
	}
	p, err := r.Queries.GetWorkProjectByUUID(ctx, db.GetWorkProjectByUUIDParams{
		OrganizationID: orgID,
		Uuid:           project,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return p.ID, true, nil
}

// TaskResolver resolves a task UUID in an organization to the objects that show
// it: whoever may view one of them sees the task (its project, or the task
// itself when it is dispatched, TMS-61). None when there is no such task.
// usecase.TaskFacts implements it (TMS-22).
type TaskResolver interface {
	TaskObjects(ctx context.Context, orgID int64, task uuid.UUID) ([]authz.Object, error)
}

// ChannelScope describes the underlying work entity and required authz relation
// for a work chat channel.
type ChannelScope struct {
	ObjectType string
	ObjectID   int64
	Relation   string
	// Announcement channels are also read by the managers of the scope (TMS-42).
	Announcement bool
}

// ChannelResolver resolves a work chat channel UUID in an organization to its
// underlying department, team, or project scope.
type ChannelResolver interface {
	ChannelScope(ctx context.Context, orgID int64, channel uuid.UUID) (ChannelScope, bool, error)
}

// DBChannelResolver resolves work chat channels from the work_channels table.
type DBChannelResolver struct {
	Queries *db.Queries
}

// ChannelScope implements ChannelResolver.
func (r DBChannelResolver) ChannelScope(ctx context.Context, orgID int64, channel uuid.UUID) (ChannelScope, bool, error) {
	if r.Queries == nil {
		return ChannelScope{}, false, nil
	}
	ch, err := r.Queries.GetWorkChannelByUUID(ctx, db.GetWorkChannelByUUIDParams{
		OrganizationID: orgID,
		Uuid:           channel,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ChannelScope{}, false, nil
	}
	if err != nil {
		return ChannelScope{}, false, err
	}
	switch {
	case ch.DepartmentID.Valid:
		return ChannelScope{ObjectType: authz.TypeDepartment, ObjectID: ch.DepartmentID.Int64, Relation: authz.Member, Announcement: ch.Announcement}, true, nil
	case ch.TeamID.Valid:
		return ChannelScope{ObjectType: authz.TypeTeam, ObjectID: ch.TeamID.Int64, Relation: authz.Member, Announcement: ch.Announcement}, true, nil
	case ch.ProjectID.Valid:
		return ChannelScope{ObjectType: authz.TypeProject, ObjectID: ch.ProjectID.Int64, Relation: authz.CanView, Announcement: ch.Announcement}, true, nil
	default:
		return ChannelScope{}, false, nil
	}
}

// SubjectLabeler returns the visibility labels a user carries (e.g.
// "team:3#member", "department:2#member"). *authz.Service satisfies this.
type SubjectLabeler interface {
	SubjectLabels(ctx context.Context, orgID int64, subject authz.Subject) ([]string, error)
}

// Authorizer grants work:{org}:project:{project}, work:{org}:task:{task}, and
// work:{org}:channel:{channel} to organization members who hold
// tenant.work.access, have the work module enabled, and hold the required
// authz relation on the underlying scope. Non-work channels are delegated to Next.
type Authorizer struct {
	Next     realtime.ChannelAuthorizer
	Resolver orgctx.Resolver
	Queries  UserLookup
	Work     Gate
	Checker  authz.Checker
	Labels   SubjectLabeler
	Projects ProjectResolver
	Tasks    TaskResolver
	Channels ChannelResolver
}

// CanSubscribeChannel implements realtime.ChannelAuthorizer.
func (a Authorizer) CanSubscribeChannel(ctx context.Context, userUUID uuid.UUID, isSuperAdmin bool, channel string) (bool, error) {
	trimmed := strings.TrimSpace(channel)
	if !strings.HasPrefix(trimmed, realtime.WorkChannelPrefix) {
		if a.Next == nil {
			return false, nil
		}
		return a.Next.CanSubscribeChannel(ctx, userUUID, isSuperAdmin, channel)
	}

	var orgUUID, targetUUID uuid.UUID
	var isTask, isChannel bool
	if o, c, ok := realtime.ParseWorkChatChannel(trimmed); ok {
		orgUUID, targetUUID = o, c
		isChannel = true
	} else if o, p, ok := realtime.ParseWorkProjectChannel(trimmed); ok {
		orgUUID, targetUUID = o, p
	} else if o, t, ok := realtime.ParseWorkTaskChannel(trimmed); ok {
		orgUUID, targetUUID = o, t
		isTask = true
	} else {
		return false, nil
	}

	if a.Resolver == nil || a.Queries == nil || a.Work == nil || a.Checker == nil {
		return false, nil
	}

	user, err := a.Queries.GetUserByUUID(ctx, userUUID)
	if err != nil {
		return false, nil
	}
	scope, err := a.Resolver.Resolve(ctx, orgUUID.String(), user.ID)
	if err != nil || !scope.Has(rbac.PermTenantWorkAccess) {
		return false, nil
	}
	if err := a.Work.Gate(ctx, scope.ID); err != nil {
		if errors.Is(err, entitlement.ErrDenied) {
			return false, nil
		}
		return false, err
	}

	if isChannel {
		if a.Channels == nil {
			return false, nil
		}
		cs, found, err := a.Channels.ChannelScope(ctx, scope.ID, targetUUID)
		if err != nil {
			return false, err
		}
		if !found {
			return false, nil
		}
		if cs.Relation == authz.Member {
			labeler := a.Labels
			if labeler == nil {
				labeler, _ = a.Checker.(SubjectLabeler)
			}
			if labeler == nil {
				return false, nil
			}
			labels, err := labeler.SubjectLabels(ctx, scope.ID, authz.User(user.ID))
			if err != nil {
				return false, err
			}
			if slices.Contains(labels, fmt.Sprintf("%s:%d#%s", cs.ObjectType, cs.ObjectID, authz.Member)) {
				return true, nil
			}
			if !cs.Announcement {
				return false, nil
			}
			return a.Checker.Check(ctx, scope.ID, authz.User(user.ID), authz.CanManage, authz.Object{Type: cs.ObjectType, ID: cs.ObjectID})
		}
		return a.Checker.Check(ctx, scope.ID, authz.User(user.ID), cs.Relation, authz.Object{Type: cs.ObjectType, ID: cs.ObjectID})
	}

	var objects []authz.Object
	if isTask {
		if a.Tasks == nil {
			return false, nil
		}
		if objects, err = a.Tasks.TaskObjects(ctx, scope.ID, targetUUID); err != nil {
			return false, err
		}
	} else {
		if a.Projects == nil {
			return false, nil
		}
		projectID, found, err := a.Projects.ProjectID(ctx, scope.ID, targetUUID)
		if err != nil {
			return false, err
		}
		if found {
			objects = []authz.Object{{Type: authz.TypeProject, ID: projectID}}
		}
	}
	for _, o := range objects {
		if ok, err := a.Checker.Check(ctx, scope.ID, authz.User(user.ID), authz.CanView, o); err != nil || ok {
			return ok && err == nil, err
		}
	}
	return false, nil
}
