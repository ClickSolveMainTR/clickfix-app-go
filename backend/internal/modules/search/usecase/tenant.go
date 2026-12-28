package usecase

import (
	"context"
	"slices"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/access"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	searchadapters "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine/adapters"
	"github.com/google/uuid"
)

// WithConversationAccess lets the tenant search apply the inbox team
// visibility rule (CF-44) to conversation and message hits.
func (s *Service) WithConversationAccess(q access.Queries) *Service {
	s.convAccess = q
	return s
}

// WorkAccess is the rule of the Labeled specs, the records of work management
// (TMS-77). *work/usecase.SearchAccess satisfies it.
type WorkAccess interface {
	// Enabled reports whether the organization has the module on.
	Enabled(ctx context.Context, org int64) (bool, error)
	// Labels filter the query of the person.
	Labels(ctx context.Context, org, user int64) ([]string, error)
	// Visible drops the hits of those specs the person may not see now.
	Visible(ctx context.Context, scope orgctx.Scope, user int64, hits []searchengine.Hit) ([]searchengine.Hit, error)
}

// WithWorkAccess adds the Labeled specs to the organization search. Without it
// they are left out: nothing would check their hits.
func (s *Service) WithWorkAccess(w WorkAccess) *Service {
	s.work = w
	return s
}

// TenantSpecs returns the organization specs the member's tenant
// permissions allow (CF-45).
func (s *Service) TenantSpecs(ctx context.Context, scope orgctx.Scope) []searchengine.Spec {
	if s == nil || s.reg == nil {
		return nil
	}
	labeled := s.labeledOn(ctx, scope.ID)
	out := make([]searchengine.Spec, 0, 4)
	for _, spec := range s.reg.Specs() {
		if !spec.Tenant || spec.Labeled && !labeled {
			continue
		}
		if spec.Permission == "" || scope.Has(spec.Permission) {
			out = append(out, spec)
		}
	}
	return out
}

// labeledOn reports whether the organization searches the Labeled specs.
func (s *Service) labeledOn(ctx context.Context, org int64) bool {
	if s.work == nil {
		return false
	}
	on, err := s.work.Enabled(ctx, org)
	if err != nil {
		s.log.Warn("tenant_search_module_failed", "organization", org, "error", err)
	}
	return on && err == nil
}

// restrictedOverfetch widens the index query when hits are dropped after it:
// conversations of a member without read_all and records of work management.
const restrictedOverfetch = 3

// TenantSearch queries the organization's indexes. The organization filter
// is always applied; spec narrows to one allowed spec. For a member without
// tenant.conversations.read_all, conversation and message hits are kept only
// when the database says the member may see the conversation (CF-44). The
// rule is checked against the database rather than indexed as a filter:
// assignment changes would otherwise have to reindex every message of the
// conversation, and a stale index must not widen visibility.
func (s *Service) TenantSearch(ctx context.Context, scope orgctx.Scope, userID int64, q, spec string, limit int) []searchengine.Hit {
	if !s.Enabled() || scope.ID <= 0 {
		return nil
	}
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	allowed := s.TenantSpecs(ctx, scope)
	specs := TenantSpecIDs(allowed, spec)
	filters, specs, labeled := s.labelFilters(ctx, scope.ID, userID, allowed, specs)
	if len(specs) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = searchengine.DefaultLimit
	}
	if limit > searchengine.MaxPaletteLimit {
		limit = searchengine.MaxPaletteLimit
	}
	restricted := !scope.CanSeeAll(access.Resource)
	fetch := limit
	if restricted || labeled {
		fetch = limit * restrictedOverfetch
	}
	hits, err := s.client.Query(ctx, searchengine.Query{
		Specs: specs, Q: q, Limit: fetch, Filter: searchengine.OrgFilter(scope.ID), Filters: filters, Snippet: true,
	})
	if err != nil {
		s.log.Warn("tenant_search_query_failed", "organization", scope.ID, "error", err)
		return nil
	}
	if restricted {
		hits = s.visibleHits(ctx, scope, userID, hits)
	}
	if labeled {
		checked, err := s.work.Visible(ctx, scope, userID, slices.Clone(hits))
		if err != nil {
			s.log.Warn("tenant_search_work_visibility_failed", "organization", scope.ID, "error", err)
			checked = slices.DeleteFunc(hits, func(h searchengine.Hit) bool { _, ok := filters[h.Spec]; return ok })
		}
		hits = checked
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// labelFilters returns the filter of every Labeled spec that is asked. When the
// labels of the person cannot be read those specs are left out of the query.
func (s *Service) labelFilters(ctx context.Context, org, user int64, allowed []searchengine.Spec, specs []string) (map[string]string, []string, bool) {
	labeled := map[string]bool{}
	for _, spec := range allowed {
		labeled[spec.ID] = spec.Labeled
	}
	if !slices.ContainsFunc(specs, func(id string) bool { return labeled[id] }) {
		return nil, specs, false
	}
	labels, err := s.work.Labels(ctx, org, user)
	if err != nil {
		s.log.Warn("tenant_search_labels_failed", "organization", org, "error", err)
		return nil, slices.DeleteFunc(specs, func(id string) bool { return labeled[id] }), false
	}
	filter, filters := searchengine.LabelFilter(org, labels), map[string]string{}
	for _, id := range specs {
		if labeled[id] {
			filters[id] = filter
		}
	}
	return filters, specs, true
}

// visibleHits drops conversation and message hits of conversations the
// member may not see. Without the access queries (or on an error) every
// such hit is dropped: the filter fails closed.
func (s *Service) visibleHits(ctx context.Context, scope orgctx.Scope, userID int64, hits []searchengine.Hit) []searchengine.Hit {
	ids := make([]uuid.UUID, 0, len(hits))
	for _, h := range hits {
		if id, ok := hitConversation(h); ok {
			ids = append(ids, id)
		}
	}
	visible := map[uuid.UUID]bool{}
	if len(ids) > 0 && s.convAccess != nil {
		v, err := access.For(ctx, s.convAccess, scope, userID)
		if err == nil {
			visible, err = v.Visible(ctx, s.convAccess, scope.ID, ids)
		}
		if err != nil {
			s.log.Warn("tenant_search_visibility_failed", "organization", scope.ID, "error", err)
			visible = map[uuid.UUID]bool{}
		}
	}
	out := hits[:0]
	for _, h := range hits {
		if id, ok := hitConversation(h); ok && !visible[id] {
			continue
		}
		out = append(out, h)
	}
	return out
}

// hitConversation returns the conversation of a conversation or message hit.
// A hit of those specs without a parsable conversation id is treated as one
// (uuid.Nil, never visible).
func hitConversation(h searchengine.Hit) (uuid.UUID, bool) {
	if h.Spec != searchadapters.SpecConversations && h.Spec != searchadapters.SpecMessages {
		return uuid.Nil, false
	}
	raw := h.ConversationID
	if raw == "" && h.Spec == searchadapters.SpecConversations {
		raw = h.ID
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, true
	}
	return id, true
}

// TenantSpecIDs narrows allowed specs to requested (empty: all allowed).
func TenantSpecIDs(allowed []searchengine.Spec, requested string) []string {
	requested = strings.TrimSpace(requested)
	out := make([]string, 0, len(allowed))
	for _, spec := range allowed {
		if requested == "" || spec.ID == requested {
			out = append(out, spec.ID)
		}
	}
	return out
}
