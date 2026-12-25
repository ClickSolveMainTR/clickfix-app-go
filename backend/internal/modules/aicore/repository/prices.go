package repository

import (
	"context"
	"errors"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ModelPrice is a model's price in USD micro-units per million tokens
// (the unit of ai.Route), from ai_model_prices.
type ModelPrice struct {
	Provider, Model string
	Input, Output   int64
	CacheRead       int64 // 0 = charged at Input
	CacheCreate     int64 // 0 = charged at Input
	ValidFrom       time.Time
	ValidTo         *time.Time
}

// Cost of one call at this price, with ai.Route.ResultCost's formula.
func (p ModelPrice) Cost(r ai.CallRecord) int64 {
	route := ai.Route{InputPrice: p.Input, OutputPrice: p.Output, CacheReadPrice: p.CacheRead, CacheCreatePrice: p.CacheCreate}
	return route.ResultCost(ai.Result{InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CacheReadTokens: r.CacheReadTokens, CacheCreateTokens: r.CacheCreateTokens})
}

// PriceReader reads ai_model_prices (CF-272, docs/AI-KATMANI.md step 5).
// Reporting only: credits, budgets and model choice still use the
// AI_<TASK>_* environment prices in aisystem; nothing in a run reads this.
type PriceReader struct{ Q *db.Queries }

// PriceAt is the price in effect for provider/model at t; ok is false when
// no price covers t.
func (r *PriceReader) PriceAt(ctx context.Context, provider, model string, t time.Time) (ModelPrice, bool, error) {
	row, err := r.Q.AIModelPriceAt(ctx, db.AIModelPriceAtParams{Provider: provider, Model: model, At: pgtype.Timestamptz{Time: t, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return ModelPrice{}, false, nil
	}
	if err != nil {
		return ModelPrice{}, false, err
	}
	return priceOf(row), true, nil
}

func priceOf(row db.AiModelPrice) ModelPrice {
	p := ModelPrice{Provider: row.Provider, Model: row.Model, Input: row.InputPriceMicros, Output: row.OutputPriceMicros,
		CacheRead: row.CacheReadPriceMicros.Int64, CacheCreate: row.CacheCreatePriceMicros.Int64, ValidFrom: row.ValidFrom.Time}
	if row.ValidTo.Valid {
		to := row.ValidTo.Time
		p.ValidTo = &to
	}
	return p
}

// UsageCost is ai_usage in [from, to) per organization, provider and model
// with its estimated cost at the price in effect for each call. The cost is
// rounded up once per group, so it can be a few micro-units below the sum of
// per-run costs (ai_runs rounds each run).
func (r *PriceReader) UsageCost(ctx context.Context, from, to time.Time) ([]db.AIUsageCostReportRow, error) {
	return r.Q.AIUsageCostReport(ctx, db.AIUsageCostReportParams{FromAt: pgtype.Timestamptz{Time: from, Valid: true}, ToAt: pgtype.Timestamptz{Time: to, Valid: true}})
}
