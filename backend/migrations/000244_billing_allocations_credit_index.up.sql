-- CF-253: ai_wallet_reserve looks up each credit lot's allocations by
-- credit_id. With only the organization index every reservation scanned all of
-- the organization's allocations once per lot (quadratic in wallet history)
-- while holding the organization lock.
CREATE INDEX IF NOT EXISTS idx_billing_allocations_org_credit ON billing_credit_allocations(organization_id, credit_id);
