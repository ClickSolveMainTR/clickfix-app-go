package usecase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/vectorstore"
	"github.com/google/uuid"
)

// The hit rate of the knowledge search on an invented shop (MCF-9): 27
// articles, single questions and conversations with the article that answers
// each. The real SearchScoped runs on Postgres; only the embedder is a
// recording, so the test needs no network and no key.
//
// After a change to the articles, the questions, the chunking or the query,
// record the vectors again:
//
//	KB_EVAL_RECORD=1 OPENAI_API_KEY=... go test ./internal/modules/knowledge/usecase -run TestKnowledgeHitRate -v
//
// OPENAI_BASE_URL and KB_EVAL_MODEL select another OpenAI-compatible endpoint
// and model. The stored recording comes from the open model bge-m3, served
// locally with its vectors padded to ai.EmbeddingDimensions. The floors below belong to the recorded model: set them again
// from the printed rates when it changes.
const evalDir = "../testdata/eval/"

type evalTurn struct{ From, Text string }

type evalQuestion struct {
	ID       string
	History  []evalTurn
	Question string
	Want     []string
}

// evalInput is the search text of a live reply: CustomerQuery of what the
// customer wrote.
func evalInput(q evalQuestion) string {
	own := []string{}
	for _, turn := range q.History {
		if turn.From == "contact" {
			own = append(own, turn.Text)
		}
	}
	return CustomerQuery(append(own, q.Question))
}

// recording answers from the recorded vectors. While recording it asks live
// and keeps what it gets.
type recording struct {
	Name    string            `json:"model"`
	Vectors map[string]string `json:"vectors"` // text → base64 of int8 components, trailing zeros cut
	live    ai.Embedder
	// missing are texts without a vector: the search goes on with words
	// alone, which would only look like a lower hit rate.
	missing []string
}

// maskNonce is the random part of a masker token ([PII_ADDRESS_<random>_0]).
// The recording leaves it out: the same text must find its vector every run.
var maskNonce = regexp.MustCompile(`(\[PII_[A-Z_]+)_[a-z]+(_\d+\])`)

func (r *recording) Model() string { return r.Name }

func (r *recording) Embed(ctx context.Context, masked []string) (ai.Embeddings, error) {
	texts := make([]string, len(masked))
	for i, text := range masked {
		texts[i] = maskNonce.ReplaceAllString(text, "$1$2")
	}
	if r.live != nil {
		got, err := r.live.Embed(ctx, texts)
		if err != nil {
			return ai.Embeddings{}, err
		}
		for i, v := range got.Vectors {
			r.Vectors[texts[i]] = packVector(v)
		}
	}
	out := ai.Embeddings{}
	for _, text := range texts {
		packed, ok := r.Vectors[text]
		if !ok {
			r.missing = append(r.missing, text)
			return ai.Embeddings{}, fmt.Errorf("no recorded vector for %q: record again, see hitrate_test.go", text)
		}
		v, err := unpackVector(packed)
		if err != nil {
			return ai.Embeddings{}, err
		}
		out.Vectors = append(out.Vectors, v)
	}
	return out, nil
}

func packVector(v []float32) string {
	peak := 0.0
	for _, x := range v {
		peak = max(peak, math.Abs(float64(x)))
	}
	out := make([]byte, len(v))
	used := 0
	for i, x := range v {
		if peak > 0 {
			out[i] = byte(int8(math.Round(float64(x) / peak * 127)))
		}
		if out[i] != 0 {
			used = i + 1
		}
	}
	return base64.StdEncoding.EncodeToString(out[:used])
}

func unpackVector(s string) ([]float32, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(raw) > ai.EmbeddingDimensions {
		return nil, errors.New("recorded vector is too long")
	}
	v := make([]float32, ai.EmbeddingDimensions)
	for i, b := range raw {
		v[i] = float32(int8(b))
	}
	return v, nil
}

func readEval(t *testing.T, name string, into any) {
	t.Helper()
	raw, err := os.ReadFile(evalDir + name)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

func evalEmbedder(t *testing.T) *recording {
	t.Helper()
	if os.Getenv("KB_EVAL_RECORD") == "" {
		rec := &recording{}
		readEval(t, "vectors.json", rec)
		return rec
	}
	name := ai.EmbeddingModel(os.Getenv("KB_EVAL_MODEL"))
	rec := &recording{Name: name, Vectors: map[string]string{}, live: ai.NewOpenAI(os.Getenv("OPENAI_API_KEY"), os.Getenv("OPENAI_BASE_URL"), name)}
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		raw, err := json.MarshalIndent(rec, "", " ")
		if err == nil {
			err = os.WriteFile(evalDir+"vectors.json", append(raw, '\n'), 0o600)
		}
		if err != nil {
			t.Error(err)
		}
	})
	return rec
}

func TestKnowledgeHitRate(t *testing.T) {
	svc, rag, org, _, actor := kbFixture(t)
	ctx := context.Background()
	recorded := evalEmbedder(t)
	rag.Embedder = recorded
	var sources []struct{ Key, Title, Text string }
	var questions []evalQuestion
	readEval(t, "sources.json", &sources)
	readEval(t, "questions.json", &questions)
	keys := map[uuid.UUID]string{}
	for _, s := range sources {
		article, err := svc.SaveArticle(ctx, org, actor, uuid.New(), model.ArticleInput{Slug: s.Key, Locale: "tr", Title: s.Title, Body: s.Text, Visibility: "public"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if err = svc.Publish(ctx, org, article.Uuid, article.Version, true); err != nil {
			t.Fatal(err)
		}
		if err = rag.Index(ctx, org, article.Uuid); err != nil {
			t.Fatal(err)
		}
		keys[article.Uuid] = s.Key
	}

	type rate struct{ first, three, total int }
	rates := map[string]*rate{"single": {}, "conversation": {}, "follow-up": {}}
	for _, q := range questions {
		hits, err := rag.SearchScoped(ctx, vectorstore.Organization(org), evalInput(q), "tr", true)
		if err != nil {
			t.Fatalf("%s: %v", q.ID, err)
		}
		// The rank of the article: chunks of one article count once.
		ranked := []string{}
		for _, hit := range hits {
			if key := keys[hit.ArticleUUID]; len(ranked) == 0 || ranked[len(ranked)-1] != key {
				ranked = append(ranked, key)
			}
		}
		kind := "single"
		if len(q.History) > 0 {
			kind = "conversation"
		}
		if strings.HasPrefix(q.ID, "f") {
			// The customer goes on with the subject without naming it.
			kind = "follow-up"
		}
		r := rates[kind]
		r.total++
		at := len(ranked)
		for _, want := range q.Want {
			for i, key := range ranked {
				if key == want {
					at = min(at, i)
				}
			}
		}
		if at == 0 {
			r.first++
		} else {
			t.Logf("not first: %s %q want %v, got %v", q.ID, q.Question, q.Want, ranked[:min(3, len(ranked))])
		}
		if at < min(3, len(ranked)) {
			r.three++
		}
	}
	if len(recorded.missing) > 0 {
		t.Fatalf("no recorded vector for %q: record again, see the top of this file", recorded.missing)
	}
	// The floors are what the code measured when the test was written. Raise
	// them when the search gets better; never lower them to get green.
	for kind, floor := range map[string]rate{
		"single": {first: 38, three: 40, total: 40},
		// 12 first with the last message alone, which found only 7 first and 10
		// among the first three of the follow-ups. The model reads ten hits.
		"conversation": {first: 11, three: 14, total: 14},
		"follow-up":    {first: 14, three: 14, total: 14},
	} {
		got := rates[kind]
		t.Logf("%s: %d of %d first, %d among the first three", kind, got.first, got.total, got.three)
		if got.total != floor.total || got.first < floor.first || got.three < floor.three {
			t.Errorf("%s questions: %+v, want at least %+v", kind, *got, floor)
		}
	}
}
