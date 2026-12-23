-- Data-loss note: removes the 'work' billing feature, any organization overrides
-- for it, and the tenant.work.* permissions and role grants.
DELETE FROM billing_entitlement_overrides
WHERE feature_id IN (SELECT id FROM billing_features WHERE key = 'work');

-- Keep the catalog row when immutable billing history references it.
ALTER TABLE billing_plan_entitlements DISABLE TRIGGER trg_billing_entitlement_guard;
DO $$ BEGIN
    DELETE FROM billing_plan_entitlements WHERE feature_id = (SELECT id FROM billing_features WHERE key = 'work');
    DELETE FROM billing_features WHERE key = 'work';
EXCEPTION WHEN foreign_key_violation THEN NULL;
END $$;
ALTER TABLE billing_plan_entitlements ENABLE TRIGGER trg_billing_entitlement_guard;

DELETE FROM role_permissions
WHERE permission_id IN (
    SELECT id FROM permissions WHERE slug IN ('tenant.work.access', 'tenant.work.admin')
);

DELETE FROM permissions WHERE slug IN ('tenant.work.access', 'tenant.work.admin');
