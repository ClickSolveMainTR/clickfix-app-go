// Package aisystem composes the AI core and knowledge base in both API and worker.
package aisystem

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	airepo "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/repository"
	aiusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aicore/usecase"
	memusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aimemory/usecase"
	billingrepo "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/billing/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/entitlements"
	kbrepo "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/repository"
	kbusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/vectorstore"
	"github.com/jackc/pgx/v5/pgxpool"
)

type System struct {
	AI     *aiusecase.Service
	KB     *kbusecase.Service
	RAG    *kbusecase.RAG
	Speech *aiusecase.MeteredTranscriber
	// Memory is the CF-216 knowledge layer (units, answer cache, case memory).
	Memory *memusecase.Service
	// Reembed rebuilds stored vectors after an embedding model change (CF-214).
	Reembed *vectorstore.Reembedder
}

// maxPrice bounds a price in micros (overflow guard for token limits).
const maxPrice = 1000000000

func price(key string) int64 {
	n, _ := strconv.ParseInt(os.Getenv(key), 10, 64)
	// Bounds prevent multiplication overflow for the request's token limits.
	if n < 1 || n > maxPrice {
		return 0
	}
	return n
}

// concurrencyWait is how long a live AI run waits for a slot of the
// organization's concurrency limit (CF-251).
const concurrencyWait = 5 * time.Second

// ReplyTimeout is AI_REPLY_TIMEOUT, the deadline of one customer reply
// generation (a Go duration such as "15s"); 0 keeps the default.
func ReplyTimeout() time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("AI_REPLY_TIMEOUT")))
	if err != nil || d < time.Second || d > 2*time.Minute {
		return 0
	}
	return d
}

// New reads provider credentials only from process environment, never request data.
// No hard-coded live rates: operators must configure effective prices before execution.
func New(pool *pgxpool.Pool, billing *billingrepo.Repository, ent *entitlements.Service, search config.SearchConfig) *System {
	anthropic := ai.NewAnthropic(os.Getenv("ANTHROPIC_API_KEY"))
	// One embedding model for every vector (CF-214); empty = ai.DefaultEmbeddingModel.
	openai := ai.NewOpenAI(os.Getenv("OPENAI_API_KEY"), os.Getenv("OPENAI_BASE_URL"), ai.EmbeddingModel(strings.TrimSpace(os.Getenv("AI_EMBEDDING_MODEL"))))
	// One usage record per model request, failed ones included (CF-272):
	// the ai_call_usage log line and, with a database, an ai_usage row.
	usage := &airepo.UsageSink{Next: ai.LogUsage{}}
	if pool != nil {
		usage.Q = db.New(pool)
	}
	anthropic.Usage = usage
	openai.Usage = usage
	// Gemini and DeepSeek (CF-272) are off until their key is set and a task
	// picks them with AI_<TASK>_PROVIDER; they only serve chat.
	compatible := map[string]*ai.HTTPProvider{}
	for kind, env := range map[string]string{ai.ProviderGemini: "GEMINI", ai.ProviderDeepSeek: "DEEPSEEK"} {
		if key := strings.TrimSpace(os.Getenv(env + "_API_KEY")); key != "" {
			p := ai.NewOpenAICompatible(kind, key, os.Getenv(env+"_BASE_URL"))
			p.Usage = usage
			compatible[kind] = p
		}
	}
	// Providers a fallback chain may name: only configured ones.
	chainProviders := map[string]ai.Provider{}
	if anthropic.Key != "" {
		chainProviders[ai.ProviderAnthropic] = anthropic
	}
	if openai.Key != "" {
		chainProviders[ai.ProviderOpenAI] = openai
	}
	for name, p := range compatible {
		chainProviders[name] = p
	}
	routes := map[string]ai.Route{}
	for _, task := range []string{"triage", "reply", "complex"} {
		prefix := "AI_" + strings.ToUpper(task)
		available := anthropic.Key != ""
		route := ai.Route{Provider: anthropic, ProviderName: ai.ProviderAnthropic, Model: ai.ModelForTask(task), InputPrice: price(prefix + "_INPUT_PRICE_MICROS"), OutputPrice: price(prefix + "_OUTPUT_PRICE_MICROS")}
		route.CacheReadPrice = price(prefix + "_CACHE_READ_PRICE_MICROS")
		route.CacheCreatePrice = price(prefix + "_CACHE_CREATE_PRICE_MICROS")
		// AI_<TASK>_MODEL picks another Anthropic model for a task (for
		// example a faster reply model, CF-251); its prices are the
		// AI_<TASK>_*_PRICE_MICROS of the same task.
		if model := strings.TrimSpace(os.Getenv(prefix + "_MODEL")); strings.HasPrefix(model, "claude-") {
			route.Model = model
		}
		if os.Getenv(prefix+"_PROVIDER") == ai.ProviderOpenAI {
			available = openai.Key != ""
			route.Provider = openai
			route.ProviderName = ai.ProviderOpenAI
			route.Model = os.Getenv(prefix + "_MODEL")
		}
		if name := os.Getenv(prefix + "_PROVIDER"); name == ai.ProviderGemini || name == ai.ProviderDeepSeek {
			p, ok := compatible[name]
			available = ok // named without its key: the task has no route
			route.Provider = p
			route.ProviderName = name
			route.Model = strings.TrimSpace(os.Getenv(prefix + "_MODEL"))
		}
		fallbackModel := os.Getenv(prefix + "_FALLBACK_MODEL")
		fallbackIn := price(prefix + "_FALLBACK_INPUT_PRICE_MICROS")
		fallbackOut := price(prefix + "_FALLBACK_OUTPUT_PRICE_MICROS")
		if route.InputPrice > 0 && route.OutputPrice > 0 && route.ProviderName == ai.ProviderAnthropic && fallbackModel != "" && openai.Key != "" && fallbackIn > 0 && fallbackOut > 0 {
			route.Provider = &ai.Failover{Primary: anthropic, Fallbacks: []ai.Fallback{{Provider: openai, Model: fallbackModel, Name: ai.ProviderOpenAI}}}
			route.InputPrice = max(route.InputPrice, fallbackIn)
			route.OutputPrice = max(route.OutputPrice, fallbackOut)
			// Fallback rates are effective upper bounds for either provider.
			route.CacheReadPrice = 0
			route.CacheCreatePrice = 0
		}
		// AI_<TASK>_FALLBACKS (CF-272): an ordered chain in place of the
		// single fallback above; unset keeps today's behaviour. The task is
		// billed at the highest rate of the chain, as with one fallback.
		if spec := strings.TrimSpace(os.Getenv(prefix + "_FALLBACKS")); spec != "" && available {
			route = withFallbacks(task, route, spec, chainProviders, price(prefix+"_INPUT_PRICE_MICROS"), price(prefix+"_OUTPUT_PRICE_MICROS"))
		}
		if route.Model != "" && available {
			routes[task] = route
		}
	}
	aiStore := airepo.New(billing, ent)
	kb := kbusecase.New(kbrepo.New(pool))
	rag := &kbusecase.RAG{KB: kb}
	reembed := &vectorstore.Reembedder{Pool: pool, Sources: []vectorstore.Source{kbusecase.ChunkSource}, Tables: VectorTables, Skip: func(err error) bool { return kbusecase.SkipReason(err) != "" }}
	if openai.Key != "" && openai.Model() != "" {
		rag.Embedder = &aiusecase.MeteredEmbedder{Raw: openai, Repo: aiStore, InputPrice: price("AI_EMBEDDING_INPUT_PRICE_MICROS")}
		reembed.Embedder = rag.Embedder
	}
	if meili := kbusecase.NewMeili(search); meili != nil {
		rag.Lexical = meili
	}
	speech := &aiusecase.MeteredTranscriber{Raw: openai, Repo: aiStore, Model: os.Getenv("AI_TRANSCRIBE_MODEL"), PricePerMinute: price("AI_TRANSCRIBE_PRICE_MICROS")}
	if openai.Key == "" {
		speech.Raw = nil
	}
	core := &aiusecase.Service{Repo: aiStore, Routes: routes, RAG: rag, ConcurrencyWait: concurrencyWait}
	return &System{Reembed: reembed, Speech: speech, KB: kb, RAG: rag, AI: core, Memory: memusecase.New(pool, core, rag.Embedder)}
}
