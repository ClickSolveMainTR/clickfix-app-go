package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	aimodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/deptscope"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/eventdispatch"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/safeconv"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/vectorstore"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/net/html"
)

// Lexical provides tenant-filtered Meilisearch candidates. Every hit is revalidated in
// Postgres: a stale index cannot expose a draft, deleted article or private revision.
type Lexical interface {
	Replace(context.Context, int64, uuid.UUID, []Document) error
	Search(context.Context, int64, string, string, bool) ([]uuid.UUID, error)
}
type Document struct {
	ID             string `json:"id"`
	OrganizationID int64  `json:"organization_id"`
	ArticleUUID    string `json:"article_uuid"`
	Locale         string `json:"locale"`
	Visibility     string `json:"visibility"`
	Content        string `json:"content"`
}
type Reranker interface {
	Rerank(context.Context, string, []model.Citation) ([]model.Citation, error)
}
type RAG struct {
	KB       *Service
	Embedder ai.Embedder
	Lexical  Lexical
	Reranker Reranker
}

func (r *RAG) Consumer() eventdispatch.Consumer {
	return eventdispatch.Consumer{Name: "knowledge.index", Events: []string{ArticlePublished, ArticleUnpublished}, Handle: func(ctx context.Context, ev events.Event) error {
		if ev.TenantID == nil {
			return model.ErrInvalid
		}
		raw, _ := ev.Payload["article_uuid"].(string)
		id, err := uuid.Parse(raw)
		if err != nil {
			return model.ErrInvalid
		}
		return r.Index(ctx, *ev.TenantID, id)
	}}
}

// Chunk preserves paragraph, heading and fenced-code boundaries when possible. Very
// large blocks are split on rune boundaries with overlap so no source bytes are dropped.
func Chunk(body string, maxRunes, overlap int) []string {
	if maxRunes < 128 {
		maxRunes = 1200
	}
	if overlap < 0 || overlap >= maxRunes {
		overlap = 100
	}
	if strings.Contains(body, "<") {
		tokenizer := html.NewTokenizer(strings.NewReader(body))
		var plain strings.Builder
		skip := false
		for {
			tt := tokenizer.Next()
			if tt == html.ErrorToken {
				break
			}
			token := tokenizer.Token()
			switch tt {
			case html.StartTagToken:
				if token.Data == "script" || token.Data == "style" {
					skip = true
				}
				if blockTags[token.Data] {
					plain.WriteString("\n\n")
				}
			case html.EndTagToken:
				if token.Data == "script" || token.Data == "style" {
					skip = false
				}
				if blockTags[token.Data] {
					plain.WriteString("\n\n")
				}
			case html.TextToken:
				if !skip {
					plain.WriteString(token.Data)
				}
			}
		}
		body = plain.String()
	}
	blocks := []string{}
	var block strings.Builder
	fenced := false
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		if !fenced && (strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#")) && block.Len() > 0 {
			blocks = append(blocks, block.String())
			block.Reset()
		}
		block.WriteString(line)
		block.WriteByte('\n')
	}
	if block.Len() > 0 {
		blocks = append(blocks, block.String())
	}
	out := []string{}
	current := ""
	flush := func() {
		if strings.TrimSpace(current) != "" {
			out = append(out, strings.TrimSpace(current))
		}
		current = ""
	}
	for _, b := range blocks {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		runes := []rune(b)
		if len(runes) > maxRunes {
			flush()
			for start := 0; start < len(runes); {
				end := min(start+maxRunes, len(runes))
				out = append(out, string(runes[start:end]))
				if end == len(runes) {
					break
				}
				start = end - overlap
			}
			continue
		}
		if utf8.RuneCountInString(current)+len(runes)+2 > maxRunes {
			flush()
		}
		if current != "" {
			current += "\n\n"
		}
		current += b
	}
	flush()
	return out
}

var (
	blockTags = map[string]bool{"p": true, "div": true, "br": true, "h1": true, "h2": true, "h3": true, "li": true, "pre": true, "table": true, "tr": true}
	blank     = regexp.MustCompile(`\s+`)
)

// validVectors accepts exactly n finite, non-zero vectors of the fixed
// embedding dimension (CF-214: the column is vector(ai.EmbeddingDimensions)).
func validVectors(vectors [][]float32, n int) bool {
	if len(vectors) != n {
		return false
	}
	for _, v := range vectors {
		if vectorstore.Check(v) != nil {
			return false
		}
	}
	return true
}

// ChunkSource is the knowledge chunk table for the shared vector helper.
// Filter args: locale, public_only.
var ChunkSource = vectorstore.Source{
	Name: "knowledge_chunks", Table: "knowledge_chunks", TextColumn: "content",
	Join: `JOIN knowledge_articles a ON a.organization_id=v.organization_id AND a.id=v.article_id
 JOIN knowledge_article_versions kv ON kv.organization_id=v.organization_id AND kv.article_id=v.article_id AND kv.version=v.version`,
	Filter: `a.deleted_at IS NULL AND a.published_version=v.version AND a.locale=@locale AND (NOT @public_only::boolean OR kv.visibility='public')`,
	// CF-222: the department filter runs on the chunk's own department_id (a
	// copy of the article's) inside the vector query, so other departments'
	// chunks do not use up the candidate limit. Shares are articles shared
	// with the viewer's department. KnowledgeChunksByIDs checks the article
	// again with the same rule.
	DepartmentVisible: `department_visible(v.organization_id,'article',v.article_id,v.department_id,@scope_departments::bigint[])`,
}

// KnowledgeMinSimilarity is the cosine similarity a chunk needs to become a
// vector candidate (lexical candidates are separate).
const KnowledgeMinSimilarity = 0.2

func (r *RAG) Index(ctx context.Context, org int64, id uuid.UUID) error {
	ctx = orgctx.WithOrganizationID(ctx, org)
	// Read first, embed masked data outside a DB lock, then compare the snapshot under lock.
	published, err := r.KB.Repo.Q.KnowledgePublished(ctx, db.KnowledgePublishedParams{OrganizationID: org, Uuid: id})
	missing := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !missing {
		return err
	}
	parts := []string{}
	vectors := [][]float32{}
	if !missing {
		if r.Embedder == nil {
			return r.skip(ctx, org, published, SkipAINotConfigured)
		}
		masker := ai.NewMasker()
		parts = Chunk(published.Title+"\n\n"+published.Body, 1200, 100)
		if len(parts) > 256 {
			return fmt.Errorf("knowledge: article exceeds 256 chunks")
		}
		// The embedding provider only reads masked text. The stored chunk of a
		// public article keeps its contact details: masked here, the support
		// number could never reach a customer again (CF-259).
		masked := make([]string, len(parts))
		for i := range parts {
			masked[i] = masker.Mask(parts[i])
			if published.Visibility == "public" {
				parts[i] = ai.MaskUnpublishable(parts[i])
			} else {
				parts[i] = masked[i]
			}
		}
		if len(parts) > 0 {
			embedded, embedErr := r.Embedder.Embed(ctx, masked)
			vectors, err = embedded.Vectors, embedErr
			if err != nil {
				if reason := SkipReason(err); reason != "" {
					return r.skip(ctx, org, published, reason)
				}
				return err
			}
			if !validVectors(vectors, len(parts)) {
				return ai.ErrInvalidOutput
			}
		}
	}
	// While the organization is being re-embedded, new vectors wait in
	// pending_* with the others and switch together (CF-214). Checked outside
	// the transaction: if the switch lands in between, the chunk stays pending
	// until the next re-embed run swaps it (it selects pending_model=target).
	transition := false
	if len(vectors) > 0 {
		searchModel, err := vectorstore.SearchModel(ctx, r.KB.Repo.Pool, ChunkSource, org, r.Embedder.Model())
		if err != nil {
			return err
		}
		transition = searchModel != r.Embedder.Model()
	}
	return r.KB.Repo.Within(ctx, func(q *db.Queries) error {
		current, err := q.KnowledgeLockArticle(ctx, db.KnowledgeLockArticleParams{OrganizationID: org, Uuid: id})
		if err != nil {
			return err
		}
		nowMissing := current.DeletedAt.Valid || !current.PublishedVersion.Valid
		if missing != nowMissing || (!missing && current.PublishedVersion.Int32 != published.PublishedVersion.Int32) {
			return fmt.Errorf("knowledge: publication changed during indexing; retry")
		}
		if err = q.KnowledgeDeleteChunks(ctx, db.KnowledgeDeleteChunksParams{OrganizationID: org, ArticleID: current.ID}); err != nil {
			return err
		}
		docs := []Document{}
		if !missing {
			for i, part := range parts {
				in := db.KnowledgeInsertChunkParams{OrganizationID: org, ArticleID: current.ID, Version: current.PublishedVersion.Int32, Ordinal: safeconv.ToInt32(i), Content: part, Embedding: vectorstore.Vector(vectors[i]), EmbeddingModel: r.Embedder.Model()}
				if transition {
					in.Embedding, in.PendingEmbedding, in.PendingModel = nil, vectorstore.Vector(vectors[i]), pgtype.Text{String: r.Embedder.Model(), Valid: true}
				}
				chunkUUID, err := q.KnowledgeInsertChunk(ctx, in)
				if err != nil {
					return err
				}
				docs = append(docs, Document{ID: chunkUUID.String(), OrganizationID: org, ArticleUUID: id.String(), Locale: current.Locale, Visibility: published.Visibility, Content: part})
			}
		}
		if missing {
			if err = q.KnowledgeClearIndexState(ctx, db.KnowledgeClearIndexStateParams{OrganizationID: org, ArticleID: current.ID}); err != nil {
				return err
			}
		} else if err = q.KnowledgeSetIndexState(ctx, db.KnowledgeSetIndexStateParams{OrganizationID: org, ArticleID: current.ID, Status: IndexIndexed, Version: current.PublishedVersion}); err != nil {
			return err
		}
		if r.Lexical != nil {
			return r.Lexical.Replace(ctx, org, id, docs)
		}
		return nil
	})
}

func (r *RAG) vectorCandidates(ctx context.Context, scope vectorstore.Scope, query, locale string, publicOnly bool) ([]model.Citation, error) {
	org := scope.OrganizationID
	target := r.Embedder.Model()
	searchModel, err := vectorstore.SearchModel(ctx, r.KB.Repo.Pool, ChunkSource, org, target)
	if err != nil {
		return nil, err
	}
	started := time.Now()
	var embedded ai.Embeddings
	switch named, ok := r.Embedder.(ai.ModelEmbedder); {
	case searchModel == target:
		embedded, err = r.Embedder.Embed(ctx, []string{query})
	case ok:
		// Re-embedding in progress: the query uses the stored vectors' model.
		embedded, err = named.EmbedModel(ctx, searchModel, []string{query})
	default:
		slog.WarnContext(ctx, "knowledge_vector_search_skipped", "organization_id", org, "reason", "embedder cannot use the stored vectors' model", "model", searchModel)
		return []model.Citation{}, nil
	}
	slog.InfoContext(ctx, "ai_stage", "stage", "embeddings", "organization_id", org, "duration_ms", time.Since(started).Milliseconds(), "failed", err != nil)
	if err != nil {
		return nil, err
	}
	if !validVectors(embedded.Vectors, 1) {
		return nil, ai.ErrInvalidOutput
	}
	restrict, viewer := deptscope.Effective(ctx).Args()
	hits, err := vectorstore.Search(ctx, r.KB.Repo.Pool, ChunkSource, scope.WithDepartments(restrict, viewer), vectorstore.Query{
		Vector: embedded.Vectors[0], Model: searchModel, MinSimilarity: KnowledgeMinSimilarity, Limit: 40,
		Args: pgx.NamedArgs{"locale": locale, "public_only": publicOnly},
	})
	if err != nil || len(hits) == 0 {
		return []model.Citation{}, err
	}
	ids := make([]int64, len(hits))
	for i, h := range hits {
		ids[i] = h.ID
	}
	rows, err := r.KB.Repo.Q.KnowledgeChunksByIDs(ctx, db.KnowledgeChunksByIDsParams{OrganizationID: org, Ids: ids, Locale: locale, PublicOnly: publicOnly, DeptRestrict: restrict, ViewerDepartments: viewer})
	if err != nil {
		return nil, err
	}
	byID := map[int64]db.KnowledgeChunksByIDsRow{}
	for _, c := range rows {
		byID[c.ID] = c
	}
	list := []model.Citation{}
	for _, h := range hits {
		if c, ok := byID[h.ID]; ok {
			list = append(list, model.Citation{ChunkUUID: c.Uuid, ArticleUUID: c.ArticleUuid, Version: c.Version, Title: c.Title, Content: c.Content, Slug: c.Slug, Locale: c.Locale, Specific: h.Specific})
		}
	}
	return list, nil
}

// Index states and the reasons an article was skipped.
const (
	IndexIndexed = "indexed"
	IndexSkipped = "skipped"

	SkipAIDisabled         = "ai_disabled"
	SkipAINotConfigured    = "ai_not_configured"
	SkipAINotEntitled      = "ai_not_entitled"
	SkipAICreditsExhausted = "ai_credits_exhausted" // #nosec G101 -- skip reason / error code, not a credential
)

// SkipReason reports why embeddings cannot be built for the organization
// right now ("" when err is a real failure that should be retried). These
// are product states, not errors: the indexer records them and moves on.
func SkipReason(err error) string {
	switch {
	case errors.Is(err, aimodel.ErrDisabled):
		return SkipAIDisabled
	case errors.Is(err, ai.ErrNotConfigured):
		return SkipAINotConfigured
	case errors.Is(err, entitlement.ErrDenied):
		return SkipAINotEntitled
	case errors.Is(err, aimodel.ErrCredits):
		return SkipAICreditsExhausted
	}
	return ""
}

// skip records that the published version was not indexed and why. Turning
// AI on re-indexes skipped articles (aicore SavePolicy).
func (r *RAG) skip(ctx context.Context, org int64, a db.KnowledgePublishedRow, reason string) error {
	slog.InfoContext(ctx, "knowledge_index_skipped", "organization_id", org, "article_uuid", a.Uuid, "reason", reason)
	return r.KB.Repo.Q.KnowledgeSetIndexState(ctx, db.KnowledgeSetIndexStateParams{
		OrganizationID: org, ArticleID: a.ID, Status: IndexSkipped, Reason: reason, Version: a.PublishedVersion,
	})
}

// Search is the organization-wide (all brands) search for internal callers:
// admin search, team chat, help center. It follows the department scope of
// ctx (CF-215, deptscope): without one only organization-wide articles are
// candidates.
func (r *RAG) Search(ctx context.Context, org int64, query, locale string, publicOnly bool) ([]model.Citation, error) {
	return r.SearchScoped(ctx, vectorstore.Organization(org), query, locale, publicOnly)
}

// SearchScoped searches inside a scope (CF-214). With a conversation scope the
// brand's chunks rank first and organization-wide chunks are the fallback;
// another brand's chunks never match. Departments (CF-222): the department
// scope of ctx (deptscope) decides which departments' chunks match; chunks of
// scope.DepartmentID rank first and organization-wide chunks are the fallback.
func (r *RAG) SearchScoped(ctx context.Context, scope vectorstore.Scope, query, locale string, publicOnly bool) ([]model.Citation, error) {
	org := scope.OrganizationID
	if org <= 0 {
		return nil, model.ErrInvalid
	}
	ctx = orgctx.WithOrganizationID(ctx, org)
	if _, ok := deptscope.From(ctx); !ok && !scope.AllDepartments {
		// A conversation scope without a department scope in ctx sees its
		// own department plus organization-wide knowledge (still closed).
		ctx = deptscope.With(ctx, deptscope.Only(scope.Departments...))
	}
	if len(query) == 0 || len(query) > 4000 || (locale != "tr" && locale != "en") {
		return nil, model.ErrInvalid
	}
	if err := ai.Guard(query); err != nil {
		return nil, err
	}
	query = ai.NewMasker().Mask(query)
	started := time.Now()
	defer func() {
		slog.InfoContext(ctx, "ai_stage", "stage", "knowledge_search_total", "organization_id", org, "duration_ms", time.Since(started).Milliseconds())
	}()
	lists, err := r.candidates(ctx, scope, query, locale, publicOnly)
	if err != nil {
		return nil, err
	}
	merged := map[uuid.UUID]model.Citation{}
	for _, list := range lists {
		for rank, c := range list {
			old := merged[c.ChunkUUID]
			c.Score = old.Score + 1/float64(60+rank+1)
			c.Specific = c.Specific || old.Specific
			merged[c.ChunkUUID] = c
		}
	}
	out := []model.Citation{}
	for _, c := range merged {
		if ai.Guard(c.Content) != nil {
			continue
		}
		c.Title = ai.NewMasker().Mask(blank.ReplaceAllString(c.Title, " "))
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		// Brand/department knowledge first; organization-wide knowledge is the fallback.
		if out[i].Specific != out[j].Specific {
			return out[i].Specific
		}
		if out[i].Score == out[j].Score {
			return out[i].ChunkUUID.String() < out[j].ChunkUUID.String()
		}
		return out[i].Score > out[j].Score
	})
	if len(out) > 10 {
		out = out[:10]
	}
	if r.Reranker != nil {
		ranked, err := r.Reranker.Rerank(ctx, query, out)
		if err != nil {
			return nil, err
		}
		// A reranker may reorder/drop existing candidates, never inject a citation or text.
		byID := map[uuid.UUID]model.Citation{}
		for _, c := range out {
			byID[c.ChunkUUID] = c
		}
		out = []model.Citation{}
		for _, c := range ranked {
			if original, ok := byID[c.ChunkUUID]; ok {
				out = append(out, original)
				delete(byID, c.ChunkUUID)
			}
		}
		// The reranker orders within a tier; it cannot lift a fallback above the brand's own knowledge.
		sort.SliceStable(out, func(i, j int) bool { return out[i].Specific && !out[j].Specific })
	}
	return out, nil
}

// candidates runs the vector and the lexical search at the same time and
// returns their ranked lists, vector first. When one of them fails the other
// one's list is used alone (MCF-8): a search service that is down for a moment
// must not hand the customer over. Only when neither has a result to give is
// the error returned.
func (r *RAG) candidates(ctx context.Context, scope vectorstore.Scope, query, locale string, publicOnly bool) ([][]model.Citation, error) {
	org := scope.OrganizationID
	var vector []model.Citation
	var vectorErr error
	var wg sync.WaitGroup
	if r.Embedder != nil {
		wg.Go(func() { vector, vectorErr = r.vectorWithRetry(ctx, scope, query, locale, publicOnly) })
	}
	started := time.Now()
	lexical, lexicalErr := r.lexicalCandidates(ctx, scope, query, locale, publicOnly)
	slog.InfoContext(ctx, "ai_stage", "stage", "lexical_search", "organization_id", org, "duration_ms", time.Since(started).Milliseconds(), "failed", lexicalErr != nil)
	wg.Wait()
	if err := ctx.Err(); err != nil && (vectorErr != nil || lexicalErr != nil) {
		// The caller gave up; half a result is no result of the search.
		return nil, err
	}
	partial := func(method string, err error) {
		slog.WarnContext(ctx, "knowledge_search_partial", "organization_id", org, "failed_method", method, "error_type", fmt.Sprintf("%T", err), "error", err)
	}
	switch {
	case r.Embedder == nil:
		return [][]model.Citation{lexical}, lexicalErr
	case SkipReason(vectorErr) != "":
		// AI is off, not configured or not in the plan: search still
		// works on the lexical index alone.
		slog.InfoContext(ctx, "knowledge_search_lexical_only", "organization_id", org, "reason", SkipReason(vectorErr))
		return [][]model.Citation{lexical}, lexicalErr
	case vectorErr != nil && lexicalErr != nil:
		return nil, errors.Join(vectorErr, lexicalErr)
	case vectorErr != nil:
		partial("vector", vectorErr)
		return [][]model.Citation{lexical}, nil
	case lexicalErr != nil:
		partial("lexical", lexicalErr)
		return [][]model.Citation{vector}, nil
	}
	return [][]model.Citation{vector, lexical}, nil
}

// embeddingSlotWait is how long the vector search waits for a free slot of
// the organization's AI call limit. The caller used to repeat the whole search
// on that error; now the lexical list would hide it.
const embeddingSlotWait = time.Second

func (r *RAG) vectorWithRetry(ctx context.Context, scope vectorstore.Scope, query, locale string, publicOnly bool) ([]model.Citation, error) {
	deadline := time.Now().Add(embeddingSlotWait)
	for {
		list, err := r.vectorCandidates(ctx, scope, query, locale, publicOnly)
		if !errors.Is(err, aimodel.ErrConcurrency) || !time.Now().Before(deadline) {
			return list, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// lexicalCandidates searches words: Meilisearch when configured, else
// Postgres. Both follow the scope and the department scope of ctx.
func (r *RAG) lexicalCandidates(ctx context.Context, scope vectorstore.Scope, query, locale string, publicOnly bool) ([]model.Citation, error) {
	org := scope.OrganizationID
	restrict, viewer := deptscope.Effective(ctx).Args()
	query = lexicalQuery(query)
	list := []model.Citation{}
	if r.Lexical == nil {
		rows, err := r.KB.Repo.Q.KnowledgeSearchLexical(ctx, db.KnowledgeSearchLexicalParams{OrganizationID: org, Locale: locale, Q: query, PublicOnly: publicOnly,
			AllBrands: scope.AllBrands, BrandID: scope.BrandID, DepartmentID: scope.DepartmentID,
			DeptRestrict: restrict, ViewerDepartments: viewer})
		if err != nil {
			return nil, err
		}
		for _, c := range rows {
			list = append(list, model.Citation{ChunkUUID: c.Uuid, ArticleUUID: c.ArticleUuid, Version: c.Version, Title: c.Title, Content: c.Content, Slug: c.Slug, Locale: c.Locale, Specific: c.Specific})
		}
		return list, nil
	}
	ids, err := r.Lexical.Search(ctx, org, query, locale, publicOnly)
	if err != nil {
		return nil, err
	}
	rows, err := r.KB.Repo.Q.KnowledgeValidChunks(ctx, db.KnowledgeValidChunksParams{OrganizationID: org, Locale: locale, Ids: ids, PublicOnly: publicOnly,
		AllBrands: scope.AllBrands, BrandID: scope.BrandID, DepartmentID: scope.DepartmentID,
		DeptRestrict: restrict, ViewerDepartments: viewer})
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]model.Citation{}
	for _, c := range rows {
		byID[c.Uuid] = model.Citation{ChunkUUID: c.Uuid, ArticleUUID: c.ArticleUuid, Version: c.Version, Title: c.Title, Content: c.Content, Slug: c.Slug, Locale: c.Locale, Specific: c.Specific}
	}
	for _, id := range ids {
		if c, ok := byID[id]; ok {
			list = append(list, c)
		}
	}
	return list, nil
}
