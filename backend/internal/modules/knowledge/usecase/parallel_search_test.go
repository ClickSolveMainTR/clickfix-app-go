package usecase

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	aimodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/vectorstore"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// hookEmbedding and hookLexical run a hook inside the search they stand for.
type hookEmbedding struct {
	fakeEmbedding
	hook func(context.Context) error
}

func (h *hookEmbedding) Embed(ctx context.Context, input []string) (ai.Embeddings, error) {
	if err := h.hook(ctx); err != nil {
		return ai.Embeddings{}, err
	}
	return h.fakeEmbedding.Embed(ctx, input)
}

type hookLexical struct {
	untrustedLexical
	hook func(context.Context) error
}

func (h *hookLexical) Search(context.Context, int64, string, string, bool) ([]uuid.UUID, error) {
	return h.ids, h.hook(context.Background())
}

func chunkIDs(hits []model.Citation) []uuid.UUID {
	out := []uuid.UUID{}
	for _, h := range hits {
		out = append(out, h.ChunkUUID)
	}
	return out
}

func nothing(context.Context) error { return nil }

// MCF-8: one search that fails for a moment leaves the other one's result.
func TestSearchSurvivesOneFailingMethod(t *testing.T) {
	svc, rag, org, _, actor := kbFixture(t)
	ctx := context.Background()
	publishInDepartment(t, svc, rag, org, actor, "vektor", "Kargo iki günde gelir.", 0)
	publishInDepartment(t, svc, rag, org, actor, "sozcuk", "Fatura e-posta ile gönderilir.", 0)
	both, err := rag.Search(ctx, org, "kargo", "tr", true)
	if err != nil || len(both) != 2 {
		t.Fatalf("both methods: %+v %v", both, err)
	}
	lexicalID := both[1].ChunkUUID
	down := errors.New("connection refused")
	fails := func(context.Context) error { return down }
	run := func(embed, lexical func(context.Context) error) ([]uuid.UUID, error) {
		rag.Embedder = &hookEmbedding{hook: embed}
		rag.Lexical = &hookLexical{untrustedLexical: untrustedLexical{ids: []uuid.UUID{lexicalID}}, hook: lexical}
		hits, err := rag.Search(ctx, org, "kargo", "tr", true)
		return chunkIDs(hits), err
	}
	if got, err := run(nothing, fails); err != nil || len(got) != 2 {
		t.Fatalf("lexical down: want the vector hits, got %v %v", got, err)
	}
	if got, err := run(fails, nothing); err != nil || !slices.Equal(got, []uuid.UUID{lexicalID}) {
		t.Fatalf("embedding down: want the lexical hit, got %v %v", got, err)
	}
	if got, err := run(fails, fails); !errors.Is(err, down) || len(got) != 0 {
		t.Fatalf("both down: %v %v", got, err)
	}
	// AI off is no failure, but then the lexical search is the only one.
	off := func(context.Context) error { return aimodel.ErrDisabled }
	if _, err := run(off, fails); !errors.Is(err, down) {
		t.Fatalf("AI off and lexical down: %v", err)
	}
	// A taken AI slot is waited for, not given up on.
	tries := 0
	busy := func(context.Context) error {
		if tries++; tries < 3 {
			return aimodel.ErrConcurrency
		}
		return nil
	}
	if got, err := run(busy, nothing); err != nil || len(got) != 2 || tries != 3 {
		t.Fatalf("busy AI slot: %v %v after %d tries", got, err, tries)
	}
}

// Each search waits until the other one runs: one after the other, this
// never ends.
func TestSearchMethodsRunTogether(t *testing.T) {
	svc, rag, org, _, actor := kbFixture(t)
	publishInDepartment(t, svc, rag, org, actor, "kargo", "Kargo iki günde gelir.", 0)
	embedding, lexical := make(chan struct{}), make(chan struct{})
	meet := func(mine, other chan struct{}) func(context.Context) error {
		return func(context.Context) error {
			close(mine)
			select {
			case <-other:
				return nil
			case <-time.After(5 * time.Second):
				return errors.New("the other search did not start")
			}
		}
	}
	rag.Embedder = &hookEmbedding{hook: meet(embedding, lexical)}
	rag.Lexical = &hookLexical{hook: meet(lexical, embedding)}
	lists, err := rag.candidates(context.Background(), vectorstore.Organization(org), "kargo", "tr", true)
	if err != nil || len(lists) != 2 || len(lists[0]) != 1 {
		t.Fatalf("lists=%+v err=%v", lists, err)
	}
}

func TestSearchStopsWithItsCaller(t *testing.T) {
	_, rag, org, _, _ := kbFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	rag.Embedder = &hookEmbedding{hook: func(ctx context.Context) error { cancel(); return ctx.Err() }}
	rag.Lexical = &hookLexical{hook: nothing}
	if hits, err := rag.Search(ctx, org, "kargo", "tr", true); !errors.Is(err, context.Canceled) || hits != nil {
		t.Fatalf("a cancelled search must fail: %v %v", hits, err)
	}
}

// The fused order is the reciprocal rank rule over (vector, lexical), cut to
// ten, whatever finishes first.
func TestSearchOrderDoesNotDependOnTiming(t *testing.T) {
	svc, rag, org, _, actor := kbFixture(t)
	ctx := context.Background()
	for i := range 12 {
		publishInDepartment(t, svc, rag, org, actor, "makale-"+string(rune('a'+i)), "Kargo bilgisi "+string(rune('a'+i)), 0)
	}
	vector, err := rag.vectorCandidates(ctx, vectorstore.Organization(org), "kargo", "tr", true)
	if err != nil || len(vector) != 12 {
		t.Fatalf("%d candidates %v", len(vector), err)
	}
	// The lexical search prefers the vector search's last three.
	ids := chunkIDs(vector)
	favored := []uuid.UUID{ids[11], ids[10], ids[9]}
	type scored struct {
		id    uuid.UUID
		score float64
	}
	want := []scored{}
	for rank, id := range ids {
		s := scored{id, 1 / float64(61+rank)}
		if at := slices.Index(favored, id); at >= 0 {
			s.score += 1 / float64(61+at)
		}
		want = append(want, s)
	}
	slices.SortFunc(want, func(a, b scored) int {
		if a.score > b.score {
			return -1
		}
		return 1
	})
	sleep := func(context.Context) error { time.Sleep(30 * time.Millisecond); return nil }
	for name, hooks := range map[string][2]func(context.Context) error{
		"vector last":  {sleep, nothing},
		"lexical last": {nothing, sleep},
	} {
		rag.Embedder = &hookEmbedding{hook: hooks[0]}
		rag.Lexical = &hookLexical{untrustedLexical: untrustedLexical{ids: favored}, hook: hooks[1]}
		hits, err := rag.Search(ctx, org, "kargo", "tr", true)
		if err != nil || len(hits) != 10 {
			t.Fatalf("%s: %d hits %v", name, len(hits), err)
		}
		for i, h := range hits {
			if h.ChunkUUID != want[i].id {
				t.Fatalf("%s: place %d is %s, want %s", name, i, h.ChunkUUID, want[i].id)
			}
		}
	}
}

// Each half alone keeps the conversation's department scope.
func TestEachMethodKeepsTheDepartmentScope(t *testing.T) {
	svc, rag, org, _, actor := kbFixture(t)
	ctx := context.Background()
	deptA, deptB := newDepartment(t, rag, org, "Teknik"), newDepartment(t, rag, org, "Satış")
	mine := publishInDepartment(t, svc, rag, org, actor, "iade-teknik", "İade otuz gündür.", deptA)
	foreign := publishInDepartment(t, svc, rag, org, actor, "iade-satis", "İade yedi gündür.", deptB)
	var foreignChunk, mineChunk uuid.UUID
	for article, target := range map[uuid.UUID]*uuid.UUID{foreign: &foreignChunk, mine: &mineChunk} {
		if err := rag.KB.Repo.Pool.QueryRow(ctx, "SELECT c.uuid FROM knowledge_chunks c JOIN knowledge_articles a ON a.id=c.article_id WHERE a.uuid=$1", article).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	down := func(context.Context) error { return errors.New("down") }
	for name, hooks := range map[string][2]func(context.Context) error{"vector only": {nothing, down}, "lexical only": {down, nothing}} {
		rag.Embedder = &hookEmbedding{hook: hooks[0]}
		rag.Lexical = &hookLexical{untrustedLexical: untrustedLexical{ids: []uuid.UUID{foreignChunk, mineChunk}}, hook: hooks[1]}
		hits, err := rag.SearchScoped(ctx, vectorstore.Conversation(org, pgtype.UUID{}, dept(deptA)), "İade", "tr", true)
		if err != nil || !slices.Equal(articles(hits), []uuid.UUID{mine}) {
			t.Errorf("%s: %v %v, want only %v", name, articles(hits), err, mine)
		}
	}
}
