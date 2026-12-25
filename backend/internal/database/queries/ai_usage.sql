-- name: AIUsageRecord :exec
-- One model request (CF-272); organization 0 is stored as NULL (platform).
INSERT INTO ai_usage (organization_id, trace_id, purpose, provider, model, stream, input_tokens, output_tokens,
                      cache_read_tokens, cache_create_tokens, final_usage, stop_reason, latency_ms, error_kind)
VALUES (sqlc.narg(organization_id), sqlc.arg(trace_id), sqlc.arg(purpose), sqlc.arg(provider), sqlc.arg(model), sqlc.arg(stream),
        sqlc.arg(input_tokens), sqlc.arg(output_tokens), sqlc.arg(cache_read_tokens), sqlc.arg(cache_create_tokens),
        sqlc.arg(final_usage), sqlc.arg(stop_reason), sqlc.arg(latency_ms), sqlc.arg(error_kind));

-- name: AIUsageByTrace :many
SELECT * FROM ai_usage WHERE trace_id = sqlc.arg(trace_id) ORDER BY id;
