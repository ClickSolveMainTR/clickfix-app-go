-- name: AIModelPriceInsert :one
-- CF-272: an operator-entered price (reporting only for now).
INSERT INTO ai_model_prices (provider, model, input_price_micros, output_price_micros,
                             cache_read_price_micros, cache_create_price_micros, valid_from, valid_to)
VALUES (sqlc.arg(provider), sqlc.arg(model), sqlc.arg(input_price_micros), sqlc.arg(output_price_micros),
        sqlc.narg(cache_read_price_micros), sqlc.narg(cache_create_price_micros), sqlc.arg(valid_from), sqlc.narg(valid_to))
RETURNING *;

-- name: AIModelPriceAt :one
-- The price of a model in effect at a moment; the latest start wins when
-- ranges overlap.
SELECT * FROM ai_model_prices
WHERE provider = sqlc.arg(provider) AND model = sqlc.arg(model)
  AND valid_from <= sqlc.arg(at)::timestamptz AND (valid_to IS NULL OR valid_to > sqlc.arg(at)::timestamptz)
ORDER BY valid_from DESC
LIMIT 1;

-- name: AIModelPrices :many
SELECT * FROM ai_model_prices ORDER BY provider, model, valid_from DESC;

-- name: AIUsageCostReport :many
-- Per organization, provider and model: calls, tokens and the estimated
-- cost of ai_usage rows in [from, to) at the price in effect for each call
-- (cache tokens at the input price when no cache price is set, as
-- ai.Route.ResultCost). Calls without a price are counted, not costed.
SELECT u.organization_id, u.provider, u.model,
       COUNT(*)::bigint AS calls,
       COUNT(*) FILTER (WHERE u.error_kind <> '')::bigint AS failed_calls,
       COALESCE(SUM(u.input_tokens), 0)::bigint AS input_tokens,
       COALESCE(SUM(u.output_tokens), 0)::bigint AS output_tokens,
       COALESCE(SUM(u.cache_read_tokens), 0)::bigint AS cache_read_tokens,
       COALESCE(SUM(u.cache_create_tokens), 0)::bigint AS cache_create_tokens,
       COUNT(*) FILTER (WHERE p.id IS NULL)::bigint AS unpriced_calls,
       CEIL(COALESCE(SUM(
           GREATEST(u.input_tokens - u.cache_read_tokens - u.cache_create_tokens, 0)::numeric * p.input_price_micros
           + u.cache_read_tokens::numeric * COALESCE(p.cache_read_price_micros, p.input_price_micros)
           + u.cache_create_tokens::numeric * COALESCE(p.cache_create_price_micros, p.input_price_micros)
           + u.output_tokens::numeric * p.output_price_micros
       ), 0) / 1000000)::bigint AS estimated_cost_micros
FROM ai_usage u
LEFT JOIN LATERAL (
    SELECT * FROM ai_model_prices mp
    WHERE mp.provider = u.provider AND mp.model = u.model
      AND mp.valid_from <= u.created_at AND (mp.valid_to IS NULL OR mp.valid_to > u.created_at)
    ORDER BY mp.valid_from DESC
    LIMIT 1
) p ON true
WHERE u.created_at >= sqlc.arg(from_at)::timestamptz AND u.created_at < sqlc.arg(to_at)::timestamptz
GROUP BY u.organization_id, u.provider, u.model
ORDER BY u.organization_id NULLS FIRST, u.provider, u.model;
