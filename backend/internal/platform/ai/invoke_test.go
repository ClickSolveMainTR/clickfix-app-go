package ai

import (
	"context"
	"errors"
	"testing"
)

// modeProvider reports which provider method ran and the call scope it saw.
type modeProvider struct {
	mode  string
	scope callScope
}

func (p *modeProvider) Generate(ctx context.Context, _ Request) (Result, error) {
	p.mode += "generate;"
	p.scope, _ = ctx.Value(callScopeKey{}).(callScope)
	return Result{Text: "ok", FinalUsage: true, InputTokens: 1, OutputTokens: 1, Calls: []ToolCall{}}, nil
}

func (p *modeProvider) Stream(ctx context.Context, _ Request, emit Delta) (Result, error) {
	p.mode += "stream;"
	p.scope, _ = ctx.Value(callScopeKey{}).(callScope)
	if emit != nil {
		_ = emit("ok")
	}
	return Result{Text: "ok", FinalUsage: true, InputTokens: 1, OutputTokens: 1, Calls: []ToolCall{}}, nil
}

// CF-272 step 4: Invoke drives the provider exactly as aicore and the
// assistant did before (Emit > tools > Stream > Generate).
func TestInvokeModes(t *testing.T) {
	tools := []Tool{{Name: "t", Schema: map[string]any{"type": "object"}}}
	runner := func(context.Context, ToolCall) (ToolResult, error) { return ToolResult{}, nil }
	emitted := ""
	emit := func(s string) error { emitted += s; return nil }
	for _, tc := range []struct {
		name string
		call Call
		want string
	}{
		{"generate", Call{}, "generate;"},
		{"stream", Call{Stream: true}, "stream;"},
		{"tools win over stream", Call{Stream: true, Req: Request{Tools: tools}, Rounds: 3, Runner: runner}, "generate;"},
		{"emit streams", Call{Emit: emit, Rounds: 2, Runner: runner}, "stream;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &modeProvider{}
			tc.call.Provider = p
			tc.call.Organization, tc.call.Purpose = 5, "reply"
			out, err := Invoke(context.Background(), tc.call)
			if err != nil || out.Text != "ok" || p.mode != tc.want {
				t.Fatalf("mode %q err %v out %+v", p.mode, err, out)
			}
			if p.scope.org != 5 || p.scope.purpose != "reply" {
				t.Fatalf("scope %+v", p.scope)
			}
		})
	}
	if emitted != "ok" {
		t.Fatalf("emitted %q", emitted)
	}
	if _, err := Invoke(context.Background(), Call{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil provider: %v", err)
	}
}
