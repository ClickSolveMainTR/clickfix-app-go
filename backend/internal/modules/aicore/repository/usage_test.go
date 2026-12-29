package repository

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type memUsage struct {
	mu   sync.Mutex
	rows []db.AIUsageRecordParams
	err  error
	done chan struct{}
}

func (m *memUsage) AIUsageRecord(_ context.Context, p db.AIUsageRecordParams) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows = append(m.rows, p)
	if m.done != nil {
		close(m.done)
	}
	return m.err
}

type countSink struct{ n int }

func (c *countSink) RecordCall(context.Context, ai.CallRecord) { c.n++ }

// CF-272: the sink maps a call record to one ai_usage row, passes it on to
// Next, and a failed insert never reaches the caller.
func TestUsageSinkRecordsOneRow(t *testing.T) {
	q := &memUsage{err: errors.New("db down")}
	next := &countSink{}
	s := &UsageSink{Q: q, Next: next, Sync: true}
	s.RecordCall(context.Background(), ai.CallRecord{TraceID: "t", Purpose: "reply", Provider: "anthropic", Model: "m",
		InputTokens: 9, OutputTokens: -1, CacheReadTokens: 4, Latency: 1500 * time.Millisecond, ErrorKind: ai.KindRateLimited})
	if next.n != 1 || len(q.rows) != 1 {
		t.Fatalf("next %d rows %d", next.n, len(q.rows))
	}
	r := q.rows[0]
	if r.OrganizationID.Valid || r.InputTokens != 9 || r.OutputTokens != 0 || r.CacheReadTokens != 4 || r.LatencyMs != 1500 || r.ErrorKind != "rate_limited" || r.Purpose != "reply" {
		t.Fatalf("row %+v", r)
	}
	(&UsageSink{Next: next}).RecordCall(context.Background(), ai.CallRecord{})
	if next.n != 2 {
		t.Fatal("no database: still passed on")
	}
}

// The default (asynchronous) write still lands.
func TestUsageSinkWritesInBackground(t *testing.T) {
	q := &memUsage{done: make(chan struct{})}
	(&UsageSink{Q: q}).RecordCall(context.Background(), ai.CallRecord{Organization: 7, Provider: "openai", Model: "m"})
	select {
	case <-q.done:
	case <-time.After(5 * time.Second):
		t.Fatal("not written")
	}
	if !q.rows[0].OrganizationID.Valid || q.rows[0].OrganizationID.Int64 != 7 {
		t.Fatalf("row %+v", q.rows[0])
	}
}

// With a database: a real provider call (fake HTTP server) through the
// sink leaves exactly one ai_usage row per request, failed ones included.
func TestUsageSinkDatabase(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var org int64
	if err = pool.QueryRow(ctx, "INSERT INTO organizations(slug,name) VALUES($1,'AI usage test') RETURNING id", uuid.NewString()).Scan(&org); err != nil {
		t.Fatal(err)
	}
	q := db.New(pool)
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"type":"rate_limit_exceeded","message":"slow down"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"model":"gpt-test","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":3}}`))
	}))
	defer server.Close()
	p := ai.NewOpenAI("fake", server.URL, "")
	p.Usage = &UsageSink{Q: q, Sync: true}
	trace := uuid.NewString()
	callCtx := ai.WithCallScope(ctx, org, "reply")
	req := ai.Request{TraceID: trace, Model: "gpt-test", MaxTokens: 10, Turns: []ai.Turn{{Role: "user", Text: "hi"}}}
	if _, err = p.Generate(callCtx, req); err != nil {
		t.Fatal(err)
	}
	fail = true
	if _, err = p.Generate(callCtx, req); ai.KindOf(err) != ai.KindRateLimited {
		t.Fatalf("err %v", err)
	}
	rows, err := q.AIUsageByTrace(ctx, trace)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	ok, failed := rows[0], rows[1]
	if ok.OrganizationID.Int64 != org || ok.Purpose != "reply" || ok.Provider != "openai" || ok.Model != "gpt-test" || ok.InputTokens != 11 || ok.OutputTokens != 3 || !ok.FinalUsage || ok.ErrorKind != "" {
		t.Fatalf("ok row %+v", ok)
	}
	if failed.ErrorKind != "rate_limited" || failed.InputTokens != 0 {
		t.Fatalf("failed row %+v", failed)
	}
}
