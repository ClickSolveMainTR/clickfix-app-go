package usecase

import (
	"context"
	"log/slog"
	"strings"
	"time"

	kbmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/vectorstore"
)

type RetrievalResult struct {
	Citations []kbmodel.Citation
	Err       error
}

// maxQuery is the longest search text in bytes (knowledge SearchScoped).
const maxQuery = 4000

// retrieve searches the knowledge base for query, the customer's own question
// (MCF-10). A run without one searches for the end of its input.
func (s *Service) retrieve(ctx context.Context, scope vectorstore.Scope, query, input, locale string, publicOnly bool) ([]kbmodel.Citation, error) {
	org := scope.OrganizationID
	if s.RAG == nil {
		return nil, ai.ErrNotConfigured
	}
	question := query != ""
	if !question {
		query = input
	}
	if err := ai.Guard(query); err != nil {
		return nil, err
	}
	query = ai.NewMasker().Mask(query)
	switch {
	case len(query) <= maxQuery:
	case question: // the newest message comes first
		query = strings.ToValidUTF8(query[:maxQuery], "")
	default:
		query = strings.ToValidUTF8(query[len(query)-maxQuery:], "")
	}
	started := time.Now()
	citations, err := s.RAG.SearchScoped(ctx, scope, query, locale, publicOnly)
	slog.InfoContext(ctx, "ai_stage", "stage", "retrieval", "organization_id", org, "duration_ms", time.Since(started).Milliseconds(), "failed", err != nil)
	return citations, err
}

// PrefetchReply uses the same guarded, public-only retriever and metered embedder
// as regular reply runs, inside the conversation's scope (CF-214). The buffered,
// closed result is safe to cancel and join.
func (s *Service) PrefetchReply(ctx context.Context, scope vectorstore.Scope, query, input, locale string) <-chan RetrievalResult {
	org := scope.OrganizationID
	if s.RAG == nil {
		return nil
	}
	policy, err := s.Repo.Policy(ctx, org)
	if err != nil || !policy.Enabled {
		return nil
	}
	limits, err := s.Repo.Limits(ctx, policy)
	if err != nil {
		return nil
	}
	active, err := s.Repo.Billing.Q.AIActive(ctx, org)
	if err != nil || !limits.Effective.Concurrency.Allows(active, 2) {
		return nil
	}
	result := make(chan RetrievalResult, 1)
	go func() {
		defer close(result)
		citations, err := s.retrieve(ctx, scope, query, input, locale, true)
		result <- RetrievalResult{Citations: citations, Err: err}
	}()
	return result
}
