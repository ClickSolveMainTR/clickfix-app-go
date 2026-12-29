package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
)

const (
	maxEnvironmentMonitors = 20
	maxMonitorName         = 200
)

// Monitors lists the monitors of the environments of a project (TMS-57).
func (s *Projects) Monitors(ctx context.Context, org, user int64, project uuid.UUID) ([]model.EnvironmentMonitor, error) {
	p, err := s.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListWorkEnvironmentMonitors(ctx, db.ListWorkEnvironmentMonitorsParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]model.EnvironmentMonitor, 0, len(rows))
	for _, r := range rows {
		m := model.EnvironmentMonitor{
			UUID: r.Uuid, Environment: r.EnvironmentUuid, Provider: r.Provider, Name: r.ExternalName,
			CheckedAt: timePtr(r.LastCheckedAt),
		}
		if r.Provider == model.MonitorUptimeKuma {
			r.LastUp, m.CheckedAt = r.ExternalUp, timePtr(r.ExternalCheckedAt)
		}
		if r.MonitorUuid.Valid {
			id := uuid.UUID(r.MonitorUuid.Bytes)
			m.MonitorUUID, m.Name = &id, r.MonitorName.String
		}
		if r.LastUp.Valid {
			m.Up = &r.LastUp.Bool
		}
		out = append(out, m)
	}
	return out, nil
}

// MonitorOptions lists the monitors of ClickFix that can be linked. canRead is
// the organization's permission to see them.
func (s *Projects) MonitorOptions(ctx context.Context, org, user int64, project uuid.UUID, canRead bool) ([]model.MonitorOption, error) {
	if _, err := s.load(ctx, org, user, project, authz.CanEditSettings); err != nil {
		return nil, err
	}
	if !canRead {
		return nil, model.ErrForbidden
	}
	rows, err := s.q.ListWorkMonitorOptions(ctx, org)
	if err != nil {
		return nil, err
	}
	out := make([]model.MonitorOption, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.MonitorOption{UUID: r.Uuid, Name: r.Name, URL: r.Url})
	}
	return out, nil
}

// LinkMonitor links a monitor to an environment of the project.
func (s *Projects) LinkMonitor(ctx context.Context, org, user int64, project, env uuid.UUID, in model.EnvironmentMonitorInput, canRead bool) (model.EnvironmentMonitor, error) {
	var out model.EnvironmentMonitor
	p, err := s.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return out, err
	}
	in.Name = strings.TrimSpace(in.Name)
	switch in.Provider {
	case model.MonitorClickFix:
		if in.MonitorUUID == nil {
			return out, invalid("monitor_uuid", "required", "monitor_uuid is required")
		}
		if !canRead {
			return out, model.ErrForbidden
		}
		in.Name = ""
	case model.MonitorUptimeKuma:
		if n := utf8.RuneCountInString(in.Name); n == 0 || n > maxMonitorName {
			return out, invalid("name", "invalid", fmt.Sprintf("1-%d characters", maxMonitorName))
		}
		in.MonitorUUID = nil
	default:
		return out, invalid("provider", "invalid", "one of clickfix, uptime_kuma")
	}
	var link uuid.UUID
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "monitor_linked", p.Uuid, map[string]any{"monitor_link_uuid": link.String(), "environment_uuid": env.String(), "provider": in.Provider})}
	}
	err = s.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		environment, err := q.GetWorkEnvironmentForMonitor(ctx, db.GetWorkEnvironmentForMonitorParams{OrganizationID: org, ProjectID: p.ID, Uuid: env})
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, model.ErrEnvironmentNotFound
		}
		if err != nil {
			return "", nil, err
		}
		var monitor pgtype.Int8
		if in.MonitorUUID != nil {
			id, err := q.GetWorkUptimeMonitorID(ctx, db.GetWorkUptimeMonitorIDParams{OrganizationID: org, Uuid: *in.MonitorUUID})
			if errors.Is(err, pgx.ErrNoRows) {
				return "", nil, model.ErrMonitorNotFound
			}
			if err != nil {
				return "", nil, err
			}
			monitor = int8Of(id)
		}
		n, err := q.CountWorkEnvironmentMonitors(ctx, db.CountWorkEnvironmentMonitorsParams{OrganizationID: org, EnvironmentID: environment})
		if err != nil {
			return "", nil, err
		}
		if n >= maxEnvironmentMonitors {
			return "", nil, invalid("provider", "too_many", fmt.Sprintf("at most %d monitors", maxEnvironmentMonitors))
		}
		link, err = q.CreateWorkEnvironmentMonitor(ctx, db.CreateWorkEnvironmentMonitorParams{
			OrganizationID: org, ProjectID: p.ID, EnvironmentID: environment, Provider: in.Provider, UptimeMonitorID: monitor, ExternalName: in.Name,
		})
		if err != nil {
			return "", nil, mapDBError(err)
		}
		return events.WorkProjectUpdated, []string{"monitors"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID})
	})
	if err != nil {
		return out, err
	}
	all, err := s.Monitors(ctx, org, user, project)
	if err != nil {
		return out, err
	}
	for _, m := range all {
		if m.UUID == link {
			return m, nil
		}
	}
	return out, model.ErrMonitorNotFound
}

// UnlinkMonitor removes a monitor from an environment.
func (s *Projects) UnlinkMonitor(ctx context.Context, org, user int64, project, link uuid.UUID) error {
	p, err := s.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return err
	}
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "monitor_unlinked", p.Uuid, map[string]any{"monitor_link_uuid": link.String()})}
	}
	return s.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		n, err := q.DeleteWorkEnvironmentMonitor(ctx, db.DeleteWorkEnvironmentMonitorParams{OrganizationID: org, ProjectID: p.ID, Uuid: link})
		if err == nil && n == 0 {
			err = model.ErrMonitorNotFound
		}
		if err != nil {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{"monitors"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID})
	})
}
