-- CF-272 (docs/AI-KATMANI.md step 5, first part): model prices with a
-- validity range, in USD micro-units per million tokens (the unit of
-- ai.Route). Reporting only for now: credits, budgets and the model choice
-- still use the AI_<TASK>_* environment prices. No rows are seeded: live
-- rates are entered by an operator, never hard-coded.
CREATE TABLE ai_model_prices (
    id BIGSERIAL PRIMARY KEY,
    uuid UUID NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    input_price_micros BIGINT NOT NULL,
    output_price_micros BIGINT NOT NULL,
    cache_read_price_micros BIGINT,
    cache_create_price_micros BIGINT,
    valid_from TIMESTAMPTZ NOT NULL,
    valid_to TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ai_model_prices_positive_chk CHECK (input_price_micros > 0 AND output_price_micros > 0
        AND (cache_read_price_micros IS NULL OR cache_read_price_micros > 0)
        AND (cache_create_price_micros IS NULL OR cache_create_price_micros > 0)),
    CONSTRAINT ai_model_prices_range_chk CHECK (valid_to IS NULL OR valid_to > valid_from),
    CONSTRAINT ai_model_prices_start_key UNIQUE (provider, model, valid_from)
);

CREATE TRIGGER trg_ai_model_prices_updated_at BEFORE UPDATE ON ai_model_prices
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
