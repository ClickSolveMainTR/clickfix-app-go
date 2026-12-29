package usecase

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// expireBatch is how many roles one transaction removes.
const expireBatch = 200

// Expiry removes temporary access that has ended (TMS-12). The access itself
// ends on time without it; this clears the rows and tells the audit log and
// the event consumers. The actor is empty: the system did it.
type Expiry struct {
	pool     *pgxpool.Pool
	q        *db.Queries
	tuples   authz.Writer
	activity *activity.Recorder
}

// NewExpiry builds the job.
func NewExpiry(pool *pgxpool.Pool, q *db.Queries, tuples authz.Writer, rec *activity.Recorder) *Expiry {
	return &Expiry{pool: pool, q: q, tuples: tuples, activity: rec}
}

// Sweep removes everything that has expired, in all organizations, and
// returns how much it was.
func (s *Expiry) Sweep(ctx context.Context) (int, error) {
	count := 0
	for {
		n, err := s.roles(ctx)
		count += n
		if err != nil {
			return count, err
		}
		if n < expireBatch {
			break
		}
	}
	for {
		n, err := s.breakGlass(ctx)
		count += n
		if err != nil {
			return count, err
		}
		if n < expireBatch {
			break
		}
	}
	projects, err := s.q.WorkProjectsWithExpiredMembers(ctx)
	if err != nil {
		return count, err
	}
	// One project that fails does not keep the others from being cleaned.
	var failed error
	for _, p := range projects {
		n, err := s.members(ctx, p.OrganizationID, p.ProjectID)
		count += n
		failed = errors.Join(failed, err)
	}
	return count, failed
}

// roles removes one batch of roles on organizations, departments and teams.
func (s *Expiry) roles(ctx context.Context) (int, error) {
	var rows []db.WorkExpireRolesRow
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if rows, err = q.WorkExpireRoles(ctx, expireBatch); err != nil {
			return err
		}
		// audit.Append wants the organizations in order.
		slices.SortStableFunc(rows, func(a, b db.WorkExpireRolesRow) int { return cmp.Compare(a.OrganizationID, b.OrganizationID) })
		for _, r := range rows {
			ev, err := events.NewDomain(events.WorkRoleRevoked, r.OrganizationID, events.WorkPayload{EntityUUID: r.ObjectUuid, ChangedFields: []string{"roles"}})
			if err != nil {
				return err
			}
			if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity(r.ObjectType, &r.ObjectID, &r.ObjectUuid)); err != nil {
				return err
			}
		}
		for _, r := range rows {
			if err := audit.Append(ctx, q, r.OrganizationID, expiredRole(r)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		s.record(ctx, r.OrganizationID, expiredRole(r))
	}
	return len(rows), nil
}

// breakGlass reports one batch of break-glass access that has ended (TMS-13);
// the rows stay as history.
func (s *Expiry) breakGlass(ctx context.Context) (int, error) {
	var rows []db.WorkExpireBreakGlassRow
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if rows, err = q.WorkExpireBreakGlass(ctx, expireBatch); err != nil {
			return err
		}
		slices.SortFunc(rows, func(a, b db.WorkExpireBreakGlassRow) int {
			return cmp.Or(cmp.Compare(a.OrganizationID, b.OrganizationID), cmp.Compare(a.ID, b.ID))
		})
		for _, r := range rows {
			ev, err := events.NewDomain(events.WorkBreakGlassExpired, r.OrganizationID, events.WorkPayload{EntityUUID: r.Uuid})
			if err != nil {
				return err
			}
			if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_break_glass", &r.ID, &r.Uuid)); err != nil {
				return err
			}
		}
		for _, r := range rows {
			if err := audit.Append(ctx, q, r.OrganizationID, expiredBreakGlass(r)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		s.record(ctx, r.OrganizationID, expiredBreakGlass(r))
	}
	return len(rows), nil
}

// members ends the expired memberships of one project, archived or not.
func (s *Expiry) members(ctx context.Context, org, id int64) (int, error) {
	var project db.WorkProject
	var rows []db.WorkExpireProjectMembersRow
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if project, err = q.LockWorkProject(ctx, db.LockWorkProjectParams{OrganizationID: org, ID: id}); err != nil {
			return err
		}
		if rows, err = q.WorkExpireProjectMembers(ctx, db.WorkExpireProjectMembersParams{OrganizationID: org, ProjectID: id}); err != nil || len(rows) == 0 {
			return err
		}
		gone := make([]authz.Tuple, 0, len(rows))
		for _, r := range rows {
			gone = append(gone, authz.Tuple{Object: object(id), Relation: r.Role, Subject: authz.User(r.UserID)})
		}
		if err := s.tuples.Write(ctx, q, org, nil, gone); err != nil {
			return err
		}
		if err := q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: id}); err != nil {
			return err
		}
		ev, err := events.NewDomain(events.WorkProjectMemberRemoved, org, events.WorkPayload{EntityUUID: project.Uuid, ChangedFields: []string{"members"}})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_project", &project.ID, &project.Uuid)); err != nil {
			return err
		}
		for _, r := range rows {
			if err := audit.Append(ctx, q, org, expiredMember(project.Uuid, r)); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil // the project is gone, and its members with it
	}
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		s.record(ctx, org, expiredMember(project.Uuid, r))
	}
	return len(rows), nil
}

func expiredRole(r db.WorkExpireRolesRow) audit.Entry {
	return audit.Entry{Actor: audit.System(), Action: "work.roles.expired", Resource: "work.roles", ResourceUUID: r.ObjectUuid, Payload: map[string]any{
		"scope": r.ObjectType, "role": r.Role, "subject": r.SubjectType, "subject_uuid": r.SubjectUuid.String(), "expires_at": r.ExpiresAt.Time.UTC(),
	}}
}

func expiredBreakGlass(r db.WorkExpireBreakGlassRow) audit.Entry {
	return audit.Entry{Actor: audit.System(), Action: events.WorkBreakGlassExpired, Resource: model.BreakGlassResource, ResourceUUID: r.Uuid, Payload: map[string]any{
		"user_uuid": r.UserUuid.String(), "expires_at": r.ExpiresAt.Time.UTC(),
	}}
}

func expiredMember(project uuid.UUID, r db.WorkExpireProjectMembersRow) audit.Entry {
	return audit.Entry{Actor: audit.System(), Action: model.Resource + ".member_expired", Resource: model.Resource, ResourceUUID: project, Payload: map[string]any{
		"user_uuid": r.UserUuid.String(), "role": r.Role, "expires_at": r.ExpiresAt.Time.UTC(),
	}}
}

// record writes the entry to the audit log of the organization (activity).
func (s *Expiry) record(ctx context.Context, org int64, e audit.Entry) {
	s.activity.Record(orgctx.WithOrganizationID(ctx, org), nil, e.Action, e.Resource, &e.ResourceUUID, e.Payload, nil)
}
