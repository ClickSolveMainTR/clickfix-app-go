package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Gemini and DeepSeek are OpenAI-compatible chat providers at their own
// roots; an unknown kind builds nothing (CF-272).
func TestNewOpenAICompatible(t *testing.T) {
	if p := NewOpenAICompatible(ProviderGemini, "k", ""); p == nil || p.BaseURL != "https://generativelanguage.googleapis.com/v1beta/openai" || p.Kind != ProviderGemini {
		t.Fatalf("gemini = %+v", p)
	}
	if p := NewOpenAICompatible(ProviderDeepSeek, "k", " https://proxy.test/v1/ "); p == nil || p.BaseURL != "https://proxy.test/v1" {
		t.Fatalf("deepseek = %+v", p)
	}
	if NewOpenAICompatible(ProviderOpenAI, "k", "") != nil || NewOpenAICompatible("other", "k", "") != nil {
		t.Fatal("unknown kind built")
	}
	// Embeddings stay with OpenAI.
	if _, err := NewOpenAICompatible(ProviderGemini, "k", "").Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("gemini embedded")
	}
}

// DeepSeek takes JSON output, not a schema: the schema goes into the
// instructions. Gemini takes the schema like OpenAI.
func TestCompatibleSchemaRequest(t *testing.T) {
	req := Request{Instructions: "Sen bir asistansın.", Turns: []Turn{{Role: "user", Text: "x"}}, Schema: map[string]any{"type": "object", "properties": map[string]any{"answer": map[string]any{"type": "string"}}}}
	_, body := NewOpenAICompatible(ProviderDeepSeek, "k", "").body(req, false)
	format := body["response_format"].(map[string]any)
	system := body["messages"].([]any)[0].(map[string]any)["content"].(string)
	if format["type"] != "json_object" || format["json_schema"] != nil || !strings.Contains(system, `"answer"`) || !strings.HasPrefix(system, "Sen bir asistansın.") {
		t.Fatalf("deepseek body = %v", body)
	}
	_, body = NewOpenAICompatible(ProviderGemini, "k", "").body(req, false)
	if body["response_format"].(map[string]any)["type"] != "json_schema" {
		t.Fatalf("gemini body = %v", body)
	}
	// Without a schema nothing changes.
	req.Schema = nil
	_, body = NewOpenAICompatible(ProviderDeepSeek, "k", "").body(req, false)
	if body["response_format"] != nil {
		t.Fatalf("plain body = %v", body)
	}
}

// A call goes to the provider's root with its key, and the result and usage
// carry its name.
func TestCompatibleGenerate(t *testing.T) {
	var path, auth string
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &sent)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"1","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"{\"answer\":\"ok\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer server.Close()
	sink := &memorySink{}
	p := NewOpenAICompatible(ProviderDeepSeek, "ds-key", server.URL)
	p.Usage = sink
	out, err := p.Generate(context.Background(), Request{Model: "deepseek-flash", Turns: []Turn{{Role: "user", Text: "x"}}, Schema: map[string]any{"type": "object", "properties": map[string]any{"answer": map[string]any{"type": "string"}}, "required": []any{"answer"}}})
	if err != nil || path != "/chat/completions" || auth != "Bearer ds-key" || out.Provider != ProviderDeepSeek || out.InputTokens != 5 {
		t.Fatalf("out = %+v, %v (path %s)", out, err, path)
	}
	if sent["response_format"].(map[string]any)["type"] != "json_object" {
		t.Fatalf("sent = %v", sent)
	}
	if len(sink.records) != 1 || sink.records[0].Provider != ProviderDeepSeek {
		t.Fatalf("usage = %+v", sink.records)
	}
}
