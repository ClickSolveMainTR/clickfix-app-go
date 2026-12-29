-- CF-272 (docs/AI-KATMANI.md step 3): one row per model request, failed and
-- rejected ones included. ai_runs and assistant_usage stay the per-run
-- summary and the source of credits and budgets; this table is the detail
-- (tool rounds, continuations, structured repairs, failovers) linked by
-- trace_id (the run uuid). No content is stored: counts, model, timing and
-- the error kind only.
CREATE TABLE ai_usage (
    id BIGSERIAL PRIMARY KEY,
    organization_id BIGINT REFERENCES organizations(id) ON DELETE CASCADE,
    trace_id TEXT NOT NULL DEFAULT '',
    purpose TEXT NOT NULL DEFAULT '',
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    stream BOOLEAN NOT NULL DEFAULT false,
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens BIGINT NOT NULL DEFAULT 0,
    cache_create_tokens BIGINT NOT NULL DEFAULT 0,
    final_usage BOOLEAN NOT NULL DEFAULT false,
    stop_reason TEXT NOT NULL DEFAULT '',
    latency_ms BIGINT NOT NULL DEFAULT 0,
    error_kind TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ai_usage_tokens_chk CHECK (input_tokens >= 0 AND output_tokens >= 0 AND cache_read_tokens >= 0 AND cache_create_tokens >= 0 AND latency_ms >= 0),
    CONSTRAINT ai_usage_error_kind_chk CHECK (error_kind IN ('', 'rate_limited', 'quota_exceeded', 'auth', 'overloaded', 'unavailable', 'bad_request', 'refusal', 'truncated', 'invalid_output', 'not_configured', 'canceled'))
);

CREATE INDEX idx_ai_usage_org_created ON ai_usage (organization_id, created_at);
CREATE INDEX idx_ai_usage_created ON ai_usage (created_at);
CREATE INDEX idx_ai_usage_trace ON ai_usage (trace_id) WHERE trace_id <> '';
