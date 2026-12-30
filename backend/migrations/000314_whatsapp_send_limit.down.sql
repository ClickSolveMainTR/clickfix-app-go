-- Data-loss note: drops the per-number send counts. The plan feature stays in
-- billing_features when a published plan version already grants it.
DROP TABLE IF EXISTS whatsapp_send_reservations;
DROP TABLE IF EXISTS whatsapp_send_counts;

DELETE FROM billing_entitlement_overrides WHERE feature_id IN (SELECT id FROM billing_features WHERE key = 'whatsapp.messages_per_number');
DELETE FROM billing_features f WHERE f.key = 'whatsapp.messages_per_number'
    AND NOT EXISTS (SELECT 1 FROM billing_plan_entitlements e WHERE e.feature_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM billing_usage_records u WHERE u.feature_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM billing_usage_totals t WHERE t.feature_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM billing_usage_settlements s WHERE s.feature_id = f.id);
