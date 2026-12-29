package usecase

import (
	"context"
	"errors"
	"math"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/access"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	worksearch "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/search"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	"github.com/google/uuid"
)

// SearchAccess answers who finds what in the organization search (TMS-77).
// Everything it asks is asked of the use case that serves the records, so the
// search shows nothing the screens would not.
type SearchAccess struct {
	gate     *Service
	pages    *Pages
	channels *Channels
	labels   SubjectLabeler
}

// NewSearchAccess builds the rules of the organization search.
func NewSearchAccess(gate *Service, projects *Projects, channels *Channels, labels SubjectLabeler) *SearchAccess {
	return &SearchAccess{gate: gate, pages: NewPages(projects), channels: channels, labels: labels}
}

// Enabled reports whether the organization has the work module on.
func (s *SearchAccess) Enabled(ctx context.Context, org int64) (bool, error) {
	err := s.gate.Gate(ctx, org)
	if errors.Is(err, entitlement.ErrDenied) {
		return false, nil
	}
	return err == nil, err
}

// Labels are the labels of the person: the query on the work indexes is
// filtered by them.
func (s *SearchAccess) Labels(ctx context.Context, org, user int64) ([]string, error) {
	labels, err := s.labels.SubjectLabels(ctx, org, authz.User(user))
	if err != nil {
		return nil, err
	}
	departments, err := s.pages.departments(ctx, org, user)
	if err != nil {
		return nil, err
	}
	for _, d := range departments {
		labels = append(labels, worksearch.DepartmentWikiLabel(d.ID))
	}
	channels, err := s.readableChannels(ctx, org, user)
	if err != nil {
		return nil, err
	}
	for _, c := range channels {
		labels = append(labels, worksearch.ChannelLabel(c))
	}
	return labels, nil
}

func (s *SearchAccess) readableChannels(ctx context.Context, org, user int64) ([]uuid.UUID, error) {
	channels, _, err := s.channels.List(ctx, org, user, math.MaxInt32, 0)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, len(channels))
	for i, c := range channels {
		out[i] = c.UUID
	}
	return out, nil
}

// Visible keeps the hits of the work indexes the person may see now and passes
// every other hit on. The index may be behind: a record may be gone, or its
// labels old.
func (s *SearchAccess) Visible(ctx context.Context, scope orgctx.Scope, user int64, hits []searchengine.Hit) ([]searchengine.Hit, error) {
	ids := []uuid.UUID{}
	wanted := map[string]bool{}
	for _, h := range hits {
		if !isWorkSpec(h.Spec) {
			continue
		}
		wanted[h.Spec] = true
		if id, err := uuid.Parse(h.ID); err == nil {
			ids = append(ids, id)
		}
	}
	if len(wanted) == 0 {
		return hits, nil
	}
	rows, err := s.pages.q().ListWorkSearchHits(ctx, db.ListWorkSearchHitsParams{OrganizationID: scope.ID, Uuids: ids})
	if err != nil {
		return nil, err
	}
	may, err := s.may(ctx, scope, user, wanted, rows)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if may(r) {
			seen[r.Spec+":"+r.Uuid.String()] = true
		}
	}
	return slices.DeleteFunc(hits, func(h searchengine.Hit) bool {
		return isWorkSpec(h.Spec) && !seen[h.Spec+":"+h.ID]
	}), nil
}

func isWorkSpec(spec string) bool { return slices.Contains(worksearch.Specs(), spec) }

// may reads what the hits of the wanted specs need and returns the rule for
// one record.
func (s *SearchAccess) may(ctx context.Context, scope orgctx.Scope, user int64, wanted map[string]bool, rows []db.ListWorkSearchHitsRow) (func(db.ListWorkSearchHitsRow) bool, error) {
	ids, err := s.pages.projects.check.ListObjects(ctx, scope.ID, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return nil, err
	}
	projects := set(ids)

	departments := map[int64]bool{}
	if wanted[worksearch.SpecPages] {
		list, err := s.pages.departments(ctx, scope.ID, user)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			departments[d.ID] = true
		}
	}

	channels := map[uuid.UUID]bool{}
	if wanted[worksearch.SpecMessages] {
		list, err := s.readableChannels(ctx, scope.ID, user)
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			channels[c] = true
		}
	}

	// A request is a conversation: the inbox decides too (TMS-46).
	conversations := map[uuid.UUID]bool{}
	if wanted[worksearch.SpecRequests] && access.CanRead(scope) {
		var ids []uuid.UUID
		for _, r := range rows {
			if r.Spec == worksearch.SpecRequests {
				ids = append(ids, r.Uuid)
			}
		}
		viewer, err := access.For(ctx, s.pages.q(), scope, user)
		if err != nil {
			return nil, err
		}
		if conversations, err = viewer.Visible(ctx, s.pages.q(), scope.ID, ids); err != nil {
			return nil, err
		}
	}

	return func(r db.ListWorkSearchHitsRow) bool {
		switch r.Spec {
		case worksearch.SpecProjects, worksearch.SpecTasks:
			return projects[r.ProjectID]
		case worksearch.SpecRequests:
			return projects[r.ProjectID] && conversations[r.Uuid]
		case worksearch.SpecPages:
			if r.ProjectID != 0 {
				return projects[r.ProjectID]
			}
			return departments[r.DepartmentID]
		case worksearch.SpecNotes:
			return r.OwnerUserID == user
		case worksearch.SpecMessages:
			return channels[r.ChannelUuid]
		}
		return false
	}, nil
}

func set(ids []int64) map[int64]bool {
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}
