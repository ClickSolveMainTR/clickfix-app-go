package usecase

import (
	"context"
	"errors"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// SLA returns the SLA policy of a project (TMS-52). The policies themselves
// belong to the SLA module; a project only chooses one.
func (s *Projects) SLA(ctx context.Context, org, user int64, project uuid.UUID) (model.ProjectSLA, error) {
	p, err := s.load(ctx, org, user, project, authz.CanView)
	if err != nil {
		return model.ProjectSLA{}, err
	}
	policies, err := s.q.ListSLAPolicies(ctx, org)
	if err != nil {
		return model.ProjectSLA{}, err
	}
	edits, err := s.check.Check(ctx, org, authz.User(user), authz.CanEditSettings, object(p.ID))
	if err != nil {
		return model.ProjectSLA{}, err
	}
	out := model.ProjectSLA{Options: []model.SLAPolicyRef{}}
	for _, it := range policies {
		ref := model.SLAPolicyRef{UUID: it.Uuid, Name: it.Name}
		if p.SlaPolicyID.Valid && p.SlaPolicyID.Int64 == it.ID {
			out.Policy = &model.ProjectSLAPolicy{SLAPolicyRef: ref, IsActive: it.IsActive}
			out.HasHours = it.BusinessHoursID.Valid
		}
		if edits && it.IsActive {
			out.Options = append(out.Options, ref)
		}
	}
	if !out.HasHours {
		_, err := s.q.GetDefaultBusinessHours(ctx, org)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return model.ProjectSLA{}, err
		}
		out.HasHours = err == nil
	}
	return out, nil
}

// SetSLA chooses the SLA policy of a project or takes it away. The payload is
// nil when nothing changed. The SLA module follows the event and recomputes
// the open requests.
func (s *Projects) SetSLA(ctx context.Context, org, user int64, project uuid.UUID, in model.ProjectSLAInput) (model.ProjectSLA, map[string]any, error) {
	p, err := s.load(ctx, org, user, project, authz.CanEditSettings)
	if err != nil {
		return model.ProjectSLA{}, nil, err
	}
	payload := map[string]any{"policy_uuid": nil}
	var policy pgtype.Int8
	if in.PolicyUUID != nil {
		policies, err := s.q.ListActiveSLAPolicies(ctx, org)
		if err != nil {
			return model.ProjectSLA{}, nil, err
		}
		i := slices.IndexFunc(policies, func(it db.SlaPolicy) bool { return it.Uuid == *in.PolicyUUID })
		if i < 0 {
			return model.ProjectSLA{}, nil, invalid("policy_uuid", "not_found", "no active SLA policy")
		}
		policy, payload["policy_uuid"] = int8Of(policies[i].ID), policies[i].Uuid.String()
	}
	changed := false
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "sla_policy_set", p.Uuid, payload)}
	}
	err = s.change(ctx, org, user, p.ID, entry, func(q *db.Queries, cur db.WorkProject) (string, []string, error) {
		if cur.SlaPolicyID == policy {
			return "", nil, nil
		}
		changed = true
		return events.WorkProjectUpdated, []string{"sla_policy"}, q.SetWorkProjectSLAPolicy(ctx, db.SetWorkProjectSLAPolicyParams{
			OrganizationID: org, ID: cur.ID, SlaPolicyID: policy,
		})
	})
	if err != nil {
		return model.ProjectSLA{}, nil, err
	}
	if !changed {
		payload = nil
	}
	out, err := s.SLA(ctx, org, user, project)
	return out, payload, err
}
