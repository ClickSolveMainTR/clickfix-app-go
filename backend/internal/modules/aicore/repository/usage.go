package repository

import (
	"context"
	"log/slog"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/jackc/pgx/v5/pgtype"
)

// UsageWriter is the ai_usage insert (db.Queries in production).
type UsageWriter interface {
	AIUsageRecord(context.Context, db.AIUsageRecordParams) error
}

// UsageSink stores every model request in ai_usage (CF-272,
// docs/AI-KATMANI.md step 3) and passes it on to Next (the ai_call_usage
// log line). A failed insert is logged and never fails the call: credits
// and budgets are settled on ai_runs, not here. The insert runs in the
// background so it never adds to a customer reply's latency (CF-251,
// CF-262); a row can be lost if the process stops in that moment.
type UsageSink struct {
	Q    UsageWriter
	Next ai.UsageSink
	// Timeout bounds the insert (0 = 3s).
	Timeout time.Duration
	// Sync writes before RecordCall returns (tests).
	Sync bool
}

var _ ai.UsageSink = (*UsageSink)(nil)

// RecordCall implements ai.UsageSink.
func (s *UsageSink) RecordCall(ctx context.Context, r ai.CallRecord) {
	if s.Next != nil {
		s.Next.RecordCall(ctx, r)
	}
	if s.Q == nil {
		return
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	params := db.AIUsageRecordParams{
		OrganizationID: pgtype.Int8{Int64: r.Organization, Valid: r.Organization > 0},
		TraceID:        clip(r.TraceID, 100), Purpose: clip(r.Purpose, 100),
		Provider: clip(r.Provider, 50), Model: clip(r.Model, 200), Stream: r.Stream,
		InputTokens: max(r.InputTokens, 0), OutputTokens: max(r.OutputTokens, 0),
		CacheReadTokens: max(r.CacheReadTokens, 0), CacheCreateTokens: max(r.CacheCreateTokens, 0),
		FinalUsage: r.FinalUsage, StopReason: clip(r.StopReason, 50),
		LatencyMs: max(r.Latency.Milliseconds(), 0), ErrorKind: string(r.ErrorKind),
	}
	write := func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		if err := s.Q.AIUsageRecord(ctx, params); err != nil {
			slog.WarnContext(ctx, "ai_usage_record_failed", "run_uuid", r.TraceID, "organization_id", r.Organization, "error", err)
		}
	}
	if s.Sync {
		write()
		return
	}
	go write()
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
