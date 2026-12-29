package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The per-call cost uses ai.Route.ResultCost's formula: cache tokens at the
// input price when no cache price is set.
func TestModelPriceCost(t *testing.T) {
	p := ModelPrice{Input: 3_000_000, Output: 15_000_000}
	r := ai.CallRecord{InputTokens: 1000, CacheReadTokens: 400, OutputTokens: 100}
	if got := p.Cost(r); got != 4500 {
		t.Fatalf("cost %d", got)
	}
	p.CacheRead = 300_000
	if got := p.Cost(r); got != 1800+120+1500 {
		t.Fatalf("cached cost %d", got)
	}
}

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// CF-272 step 5: prices with validity ranges; the report costs each call at
// the price in effect when it was made and counts unpriced calls.
func TestPricesDatabase(t *testing.T) {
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
	q := db.New(pool)
	model := "price-test-" + uuid.NewString()[:8]
	day1 := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	day2 := day1.Add(24 * time.Hour)
	if _, err = q.AIModelPriceInsert(ctx, db.AIModelPriceInsertParams{Provider: "anthropic", Model: model, InputPriceMicros: 1_000_000, OutputPriceMicros: 2_000_000, ValidFrom: ts(day1), ValidTo: ts(day2)}); err != nil {
		t.Fatal(err)
	}
	if _, err = q.AIModelPriceInsert(ctx, db.AIModelPriceInsertParams{Provider: "anthropic", Model: model, InputPriceMicros: 3_000_000, OutputPriceMicros: 4_000_000,
		CacheReadPriceMicros: pgtype.Int8{Int64: 500_000, Valid: true}, ValidFrom: ts(day2)}); err != nil {
		t.Fatal(err)
	}
	if _, err = q.AIModelPriceInsert(ctx, db.AIModelPriceInsertParams{Provider: "anthropic", Model: model, InputPriceMicros: 0, OutputPriceMicros: 1, ValidFrom: ts(day1.Add(time.Hour))}); err == nil {
		t.Fatal("zero price accepted")
	}
	r := &PriceReader{Q: q}
	for _, tc := range []struct {
		at    time.Time
		input int64
		ok    bool
	}{
		{day1.Add(-time.Second), 0, false},
		{day1, 1_000_000, true},
		{day2.Add(-time.Second), 1_000_000, true},
		{day2, 3_000_000, true},
		{day2.Add(365 * 24 * time.Hour), 3_000_000, true},
	} {
		p, ok, err := r.PriceAt(ctx, "anthropic", model, tc.at)
		if err != nil || ok != tc.ok || p.Input != tc.input {
			t.Fatalf("at %s: %+v %v %v", tc.at, p, ok, err)
		}
	}
	var org int64
	if err = pool.QueryRow(ctx, "INSERT INTO organizations(slug,name) VALUES($1,'AI price test') RETURNING id", uuid.NewString()).Scan(&org); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		at                 time.Time
		in, cacheRead, out int64
		kind               string
	}{
		{day1.Add(time.Hour), 1000, 0, 500, ""},             // 1000*1 + 500*2 = 2000
		{day2.Add(time.Hour), 1000, 400, 100, ""},           // 600*3 + 400*0.5 + 100*4 = 2400
		{day1.Add(-time.Hour), 999, 0, 999, "rate_limited"}, // no price: counted, not costed
	} {
		if _, err = pool.Exec(ctx, `INSERT INTO ai_usage(organization_id, provider, model, input_tokens, cache_read_tokens, output_tokens, error_kind, created_at)
			VALUES($1,'anthropic',$2,$3,$4,$5,$6,$7)`, org, model, row.in, row.cacheRead, row.out, row.kind, row.at); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := r.UsageCost(ctx, day1.Add(-2*time.Hour), day2.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var got *db.AIUsageCostReportRow
	for i := range rows {
		if rows[i].Model == model && rows[i].OrganizationID.Int64 == org {
			got = &rows[i]
		}
	}
	if got == nil {
		t.Fatalf("no row for %s: %+v", model, rows)
	}
	// (1000*1e6 + 500*2e6 + 600*3e6 + 400*5e5 + 100*4e6) / 1e6 = 2000 + 2400.
	if got.Calls != 3 || got.FailedCalls != 1 || got.UnpricedCalls != 1 || got.EstimatedCostMicros != 4400 || got.InputTokens != 2999 {
		t.Fatalf("report %+v", *got)
	}
}
