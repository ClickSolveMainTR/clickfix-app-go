INSERT INTO permissions (name, slug) VALUES
    ('Access work management', 'tenant.work.access'),
    ('Administer work management', 'tenant.work.admin')
ON CONFLICT (slug) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.scope = 'tenant'
  AND r.organization_id IS NULL
  AND r.slug IN ('owner', 'admin', 'supervisor', 'member', 'agent', 'light_agent')
  AND p.slug = 'tenant.work.access'
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.scope = 'tenant'
  AND r.organization_id IS NULL
  AND r.slug IN ('owner', 'admin')
  AND p.slug = 'tenant.work.admin'
ON CONFLICT DO NOTHING;

INSERT INTO billing_features (key, kind, label_tr, label_en, unit, aggregation, period, default_bool)
VALUES ('work', 'boolean', 'İş Yönetimi', 'Work management', '', 'none', 'none', false)
ON CONFLICT (key) DO NOTHING;
