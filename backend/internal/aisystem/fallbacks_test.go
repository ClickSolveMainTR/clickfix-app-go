package aisystem

import (
	"reflect"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
)

func TestParseFallbacks(t *testing.T) {
	openai, gemini := &ai.HTTPProvider{}, &ai.HTTPProvider{}
	providers := map[string]ai.Provider{ai.ProviderOpenAI: openai, ai.ProviderGemini: gemini}
	links, skipped, err := parseFallbacks(" openai:gpt-x:10:20 , deepseek:ds:1:1, gemini:g-x:0:5, gemini:g-y:30:40 ,", providers)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, l := range links {
		names = append(names, l.fallback.Name+":"+l.fallback.Model)
	}
	if !reflect.DeepEqual(names, []string{"openai:gpt-x", "gemini:g-y"}) {
		t.Fatalf("links = %v", names)
	}
	if links[1].fallback.Provider != gemini || links[1].inPrice != 30 || links[1].outPrice != 40 {
		t.Fatalf("gemini link = %+v", links[1])
	}
	// No key for deepseek, no input price for g-x: skipped, order kept.
	if !reflect.DeepEqual(skipped, []string{"deepseek:ds", "gemini:g-x"}) {
		t.Fatalf("skipped = %v", skipped)
	}
	for _, bad := range []string{"openai:gpt-x", "openai::1:2", "openai:gpt-x:a:2", "openai:gpt-x:1:2:3"} {
		if _, _, err := parseFallbacks(bad, providers); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
}

func fallbackEnv(t *testing.T) {
	t.Helper()
	t.Setenv("ANTHROPIC_API_KEY", "a-key")
	t.Setenv("OPENAI_API_KEY", "o-key")
	t.Setenv("GEMINI_API_KEY", "g-key")
	t.Setenv("DEEPSEEK_API_KEY", "")
	for _, task := range []string{"TRIAGE", "REPLY", "COMPLEX"} {
		for _, k := range []string{"PROVIDER", "MODEL", "FALLBACKS", "FALLBACK_MODEL", "FALLBACK_INPUT_PRICE_MICROS", "FALLBACK_OUTPUT_PRICE_MICROS", "CACHE_READ_PRICE_MICROS", "CACHE_CREATE_PRICE_MICROS"} {
			t.Setenv("AI_"+task+"_"+k, "")
		}
		t.Setenv("AI_"+task+"_INPUT_PRICE_MICROS", "100")
		t.Setenv("AI_"+task+"_OUTPUT_PRICE_MICROS", "200")
	}
}

// AI_<TASK>_FALLBACKS builds an ordered chain at the highest rate; unset
// keeps the route as before (CF-272).
func TestFallbackChainRoutes(t *testing.T) {
	fallbackEnv(t)
	t.Setenv("AI_REPLY_CACHE_READ_PRICE_MICROS", "5")
	t.Setenv("AI_REPLY_FALLBACKS", "openai:gpt-x:150:180,deepseek:ds:1:1,gemini:g-x:90:400")
	routes := New(nil, nil, nil, config.SearchConfig{}).AI.Routes

	reply := routes["reply"]
	chain, ok := reply.Provider.(*ai.Failover)
	if !ok {
		t.Fatalf("reply provider = %T", reply.Provider)
	}
	if p, _ := chain.Primary.(*ai.HTTPProvider); p == nil || p.Kind != ai.ProviderAnthropic {
		t.Fatalf("primary = %+v", chain.Primary)
	}
	var got []string
	for _, f := range chain.Fallbacks {
		got = append(got, f.Name+":"+f.Model)
	}
	if strings.Join(got, ",") != "openai:gpt-x,gemini:g-x" {
		t.Fatalf("fallbacks = %v", got)
	}
	if reply.InputPrice != 150 || reply.OutputPrice != 400 || reply.CacheReadPrice != 0 {
		t.Fatalf("prices = %d/%d cache %d", reply.InputPrice, reply.OutputPrice, reply.CacheReadPrice)
	}
	// Unset: the anthropic provider itself, prices untouched.
	triage := routes["triage"]
	if _, isChain := triage.Provider.(*ai.Failover); isChain || triage.InputPrice != 100 || triage.OutputPrice != 200 {
		t.Fatalf("triage = %+v", triage)
	}
}

// A broken list or a task without its own prices keeps today's route.
func TestFallbackChainKeepsRouteOnError(t *testing.T) {
	fallbackEnv(t)
	t.Setenv("AI_REPLY_FALLBACKS", "openai:gpt-x")
	t.Setenv("AI_COMPLEX_FALLBACKS", "openai:gpt-x:1:1")
	t.Setenv("AI_COMPLEX_INPUT_PRICE_MICROS", "")
	routes := New(nil, nil, nil, config.SearchConfig{}).AI.Routes
	for _, task := range []string{"reply", "complex"} {
		if _, isChain := routes[task].Provider.(*ai.Failover); isChain {
			t.Fatalf("%s got a chain", task)
		}
	}
	if routes["reply"].InputPrice != 100 {
		t.Fatalf("reply prices changed: %+v", routes["reply"])
	}
}
