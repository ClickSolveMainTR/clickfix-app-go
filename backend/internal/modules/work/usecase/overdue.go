package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const overdueKind = "overdue_notices"

// overdueBatch is how many overdue tasks one run tells per organization; the
// rest come in the next runs.
const overdueBatch = 200

// OverdueNotices tell the managers of a project at once that one of its tasks
// missed its due date (CF-297). An organization turns it on. The managers are
// the project's own and those of its owner department who hold work access
// and may see the project; each task is told once for each due date.
type OverdueNotices struct {
	projects *Projects
	members  MemberScopes
	module   *Service
	now      func() time.Time
}

// NewOverdueNotices builds them; module is nil where the routes gate the
// module.
func NewOverdueNotices(projects *Projects, members MemberScopes, module *Service) *OverdueNotices {
	return &OverdueNotices{projects: projects, members: members, module: module, now: time.Now}
}

// SetClock replaces the clock in tests.
func (s *OverdueNotices) SetClock(now func() time.Time) { s.now = now }

func (s *OverdueNotices) q() *db.Queries { return s.projects.q }

// Settings are the organization's settings.
func (s *OverdueNotices) Settings(ctx context.Context, org orgctx.Scope) (model.OverdueSettings, error) {
	on, err := s.q().GetWorkOverdueSettings(ctx, org.ID)
	return model.OverdueSettings{Enabled: on, CanManage: org.Has(rbac.PermTenantWorkAdmin)}, err
}

// SaveSettings changes them; it needs tenant.work.admin.
func (s *OverdueNotices) SaveSettings(ctx context.Context, org orgctx.Scope, user int64, in model.OverdueSettingsInput) (model.OverdueSettings, bool, error) {
	if !org.Has(rbac.PermTenantWorkAdmin) {
		return model.OverdueSettings{}, false, model.ErrForbidden
	}
	if in.Enabled == nil {
		return model.OverdueSettings{}, false, invalid("enabled", "required", "enabled is required")
	}
	out := model.OverdueSettings{CanManage: true}
	changed := false
	err := s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := q.LockWorkConfig(ctx, org.ID); err != nil {
			return err
		}
		cur, err := q.GetWorkOverdueSettings(ctx, org.ID)
		if err != nil {
			return err
		}
		out.Enabled = cur
		if cur == *in.Enabled {
			return nil
		}
		changed = true
		if out.Enabled, err = q.SaveWorkOverdueSettings(ctx, db.SaveWorkOverdueSettingsParams{OrganizationID: org.ID, Enabled: *in.Enabled, UpdatedBy: int8Of(user)}); err != nil {
			return err
		}
		ev, err := events.NewDomain(events.WorkConfigUpdated, org.ID, events.WorkPayload{EntityUUID: org.UUID, ChangedFields: []string{overdueKind}})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity(authz.TypeOrganization, &org.ID, &org.UUID).WithActor(user)); err != nil {
			return err
		}
		return audit.Append(ctx, q, org.ID, OverdueEntry(user, org.UUID, out))
	})
	return out, changed, err
}

// OverdueEntry is the audit entry of changed settings.
func OverdueEntry(user int64, org uuid.UUID, s model.OverdueSettings) audit.Entry {
	return audit.Entry{
		Actor: audit.User(user), Action: model.ConfigResource + ".updated", Resource: model.ConfigResource, ResourceUUID: org,
		Payload: map[string]any{"scope": authz.TypeOrganization, "kind": overdueKind, "enabled": s.Enabled},
	}
}

// Run is the job: in every organization that turned it on, the tasks whose
// due date passed before today (in its time zone) are told to their
// managers. It returns how many tasks were told.
func (s *OverdueNotices) Run(ctx context.Context) (int, error) {
	orgs, err := s.q().ListWorkOverdueOrganizations(ctx)
	if err != nil {
		return 0, err
	}
	told := 0
	var errs []error
	for _, o := range orgs {
		n, err := s.runOrg(ctx, o)
		told += n
		if err != nil {
			errs = append(errs, err)
		}
	}
	return told, errors.Join(errs...)
}

func (s *OverdueNotices) runOrg(ctx context.Context, o db.ListWorkOverdueOrganizationsRow) (int, error) {
	if s.module != nil {
		if err := s.module.Gate(ctx, o.OrganizationID); errors.Is(err, entitlement.ErrDenied) {
			return 0, nil
		} else if err != nil {
			return 0, err
		}
	}
	loc, err := time.LoadLocation(o.Timezone)
	if err != nil {
		loc = time.UTC
	}
	y, m, d := s.now().In(loc).Date()
	today := pgtype.Date{Time: time.Date(y, m, d, 0, 0, 0, 0, time.UTC), Valid: true}
	told := 0
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		// Claiming records the notices in the same transaction as the events:
		// either both stay or neither does.
		tasks, err := q.ClaimWorkOverdueTasks(ctx, db.ClaimWorkOverdueTasksParams{OrganizationID: o.OrganizationID, Today: today, MaxTasks: overdueBatch})
		if err != nil {
			return err
		}
		managers := map[int64][]int64{}
		for _, t := range tasks {
			people, ok := managers[t.ProjectID]
			if !ok {
				if people, err = s.managers(ctx, q, o.OrganizationID, t.ProjectID, t.OwnerDepartmentID); err != nil {
					return err
				}
				managers[t.ProjectID] = people
			}
			if len(people) == 0 {
				continue
			}
			ev, err := events.NewDomain(events.WorkTaskOverdue, o.OrganizationID, events.WorkTaskOverduePayload{
				TaskUUID: t.Uuid, DueDate: t.DueDate.Time.Format(time.DateOnly), UserIDs: people,
			})
			if err != nil {
				return err
			}
			if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_task", &t.ID, &t.Uuid)); err != nil {
				return err
			}
			told++
		}
		return nil
	})
	return told, err
}

// managers are the managers of the project who still hold work access and
// may see it.
func (s *OverdueNotices) managers(ctx context.Context, q *db.Queries, org, project, department int64) ([]int64, error) {
	ids, err := q.ListWorkOverdueManagers(ctx, db.ListWorkOverdueManagersParams{OrganizationID: org, ProjectID: project, DepartmentID: department})
	if err != nil {
		return nil, err
	}
	out := []int64{}
	for _, user := range ids {
		scope, err := s.members.ResolveMember(ctx, org, user)
		if err != nil || !scope.Has(rbac.PermTenantWorkAccess) {
			continue // left the organization or lost work access
		}
		see, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanView, authz.Object{Type: authz.TypeProject, ID: project})
		if err != nil {
			return nil, err
		}
		if see {
			out = append(out, user)
		}
	}
	return out, nil
}
