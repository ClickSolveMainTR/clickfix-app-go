package ai

import (
	"context"
	"log/slog"
	"time"
)

// CallRecord is one provider request: exactly one per HTTP call to a model,
// failed and rejected ones included (CF-272, docs/AI-KATMANI.md). A run in
// ai_runs or a turn in assistant_usage can span several of these (tool
// rounds, continuations, a structured repair, a failover); TraceID links
// them back to that run.
type CallRecord struct {
	TraceID string
	// Organization and Purpose come from WithCallScope (0 / "" when the
	// caller set none, e.g. platform-level drafting).
	Organization int64
	Purpose      string
	Provider     string
	Model        string
	// Stream is true for a streamed call.
	Stream bool
	// Token counts as the provider billed them. InputTokens is every input
	// token, cache reads and writes included (as Result.InputTokens);
	// CacheRead/CacheCreate are the cached shares.
	InputTokens       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheCreateTokens int64
	// FinalUsage is false when the provider's usage report was not seen
	// (an interrupted stream): the counts are then a lower bound.
	FinalUsage bool
	StopReason string
	Latency    time.Duration
	// ErrorKind is "" for a successful call.
	ErrorKind ErrorKind
}

// UsageSink receives every CallRecord. It must not block for long and must
// not fail the call: recording is best effort at this layer; the run-level
// reservation in aicore stays the source of truth for credits and budgets.
type UsageSink interface {
	RecordCall(context.Context, CallRecord)
}

// LogUsage writes each record as one structured log line ("ai_call_usage").
// It is the first sink; a database sink (ai_usage table) can replace it
// without touching providers or callers.
type LogUsage struct{}

// RecordCall implements UsageSink.
func (LogUsage) RecordCall(ctx context.Context, r CallRecord) {
	slog.InfoContext(ctx, "ai_call_usage", "run_uuid", r.TraceID, "organization_id", r.Organization, "purpose", r.Purpose,
		"provider", r.Provider, "model", r.Model, "stream", r.Stream,
		"input_tokens", r.InputTokens, "output_tokens", r.OutputTokens,
		"cache_read_input_tokens", r.CacheReadTokens, "cache_creation_input_tokens", r.CacheCreateTokens,
		"final_usage", r.FinalUsage, "stop_reason", r.StopReason, "latency_ms", r.Latency.Milliseconds(), "error_kind", string(r.ErrorKind))
}

type callScopeKey struct{}

type callScope struct {
	org     int64
	purpose string
}

// WithCallScope labels the provider calls made with ctx: the organization
// (0 = platform) and the purpose (an aicore task, "assistant:chat", ...).
func WithCallScope(ctx context.Context, org int64, purpose string) context.Context {
	return context.WithValue(ctx, callScopeKey{}, callScope{org: org, purpose: purpose})
}

// record sends one call to the provider's sink, if any.
func (p *HTTPProvider) record(ctx context.Context, req Request, out Result, err error, stream bool, started time.Time) {
	if p.Usage == nil {
		return
	}
	scope, _ := ctx.Value(callScopeKey{}).(callScope)
	model := out.Model
	if model == "" {
		model = req.Model
	}
	p.Usage.RecordCall(context.WithoutCancel(ctx), CallRecord{
		TraceID: req.TraceID, Organization: scope.org, Purpose: scope.purpose,
		Provider: p.Kind, Model: model, Stream: stream,
		InputTokens: max(out.InputTokens, 0), OutputTokens: max(out.OutputTokens, 0),
		CacheReadTokens: max(out.CacheReadTokens, 0), CacheCreateTokens: max(out.CacheCreateTokens, 0),
		FinalUsage: out.FinalUsage, StopReason: out.StopReason, Latency: time.Since(started), ErrorKind: KindOf(err),
	})
}
