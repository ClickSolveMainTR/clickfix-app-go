// Package live authorizes Centrifugo channel subscriptions for the work
// management module (TMS-16).
package live

import (
	"context"
	"errors"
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

// TaskResolver resolves a task UUID in an organization to its owning project's
// internal ID.
// TODO(TMS-22): implement once the tasks table exists.
type TaskResolver interface {
	TaskProjectID(ctx context.Context, orgID int64, task uuid.UUID) (int64, bool, error)
}

// Authorizer grants work:{org}:project:{project} and work:{org}:task:{task} to
// organization members who hold tenant.work.access, have the work module
// enabled, and hold authz.CanView on the project. Chat channels are always
// denied until TMS-39. Non-work channels are delegated to Next.
type Authorizer struct {
	Next     realtime.ChannelAuthorizer
	Resolver orgctx.Resolver
	Queries  UserLookup
	Work     Gate
	Checker  authz.Checker
	Projects ProjectResolver
	Tasks    TaskResolver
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

	// Chat channels are named now and always denied until TMS-39.
	if _, _, ok := realtime.ParseWorkChatChannel(trimmed); ok {
		return false, nil
	}

	var orgUUID, targetUUID uuid.UUID
	var isTask bool
	if o, p, ok := realtime.ParseWorkProjectChannel(trimmed); ok {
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

	var projectID int64
	var found bool
	if isTask {
		if a.Tasks == nil {
			return false, nil
		}
		projectID, found, err = a.Tasks.TaskProjectID(ctx, scope.ID, targetUUID)
	} else {
		if a.Projects == nil {
			return false, nil
		}
		projectID, found, err = a.Projects.ProjectID(ctx, scope.ID, targetUUID)
	}
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}

	ok, err := a.Checker.Check(ctx, scope.ID, authz.User(user.ID), authz.CanView, authz.Object{Type: authz.TypeProject, ID: projectID})
	if err != nil {
		return false, err
	}
	return ok, nil
}
