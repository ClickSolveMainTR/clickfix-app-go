package aisystem

import (
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
)

// Gemini and DeepSeek serve a task only when it names them and their key
// is set (CF-272); otherwise nothing changes.
func TestCompatibleProviderRoutes(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "a-key")
	t.Setenv("GEMINI_API_KEY", "g-key")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("AI_REPLY_PROVIDER", ai.ProviderGemini)
	t.Setenv("AI_REPLY_MODEL", "gemini-test")
	t.Setenv("AI_COMPLEX_PROVIDER", ai.ProviderDeepSeek)
	t.Setenv("AI_COMPLEX_MODEL", "deepseek-test")
	t.Setenv("AI_TRIAGE_PROVIDER", "")
	routes := New(nil, nil, nil, config.SearchConfig{}).AI.Routes
	reply, ok := routes["reply"]
	if p, isHTTP := reply.Provider.(*ai.HTTPProvider); !ok || reply.ProviderName != ai.ProviderGemini || reply.Model != "gemini-test" || !isHTTP || p.Kind != ai.ProviderGemini {
		t.Fatalf("reply = %+v", reply)
	}
	if _, ok := routes["complex"]; ok {
		t.Fatal("deepseek without its key got a route")
	}
	if triage := routes["triage"]; triage.ProviderName != ai.ProviderAnthropic {
		t.Fatalf("triage = %+v", triage)
	}
}
