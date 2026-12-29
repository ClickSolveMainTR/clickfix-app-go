-- TMS-46: a request is a conversation that belongs to a project.
--
-- The link has its own table on purpose: conversations are read all over the
-- inbox, and whoever sees one there need not see its project.

-- 1. Statuses and categories of requests: two more kinds of sets (TMS-21).
-- A request status is one of the states of the conversation, freely named.
ALTER TABLE work_config_sets DROP CONSTRAINT chk_work_config_sets_kind;
ALTER TABLE work_config_sets ADD CONSTRAINT chk_work_config_sets_kind
    CHECK (kind IN ('status', 'label', 'priority', 'request_status', 'request_category'));
ALTER TABLE work_config_items DROP CONSTRAINT chk_work_config_items_category;
ALTER TABLE work_config_items ADD CONSTRAINT chk_work_config_items_category CHECK (
    (kind IN ('status', 'request_status')) = (category IS NOT NULL)
    AND (kind <> 'status' OR category IN ('todo', 'in_progress', 'in_review', 'done', 'cancelled'))
    AND (kind <> 'request_status' OR category IN ('open', 'pending', 'resolved')));

CREATE FUNCTION work_seed_request_config(org BIGINT) RETURNS void AS $$
    INSERT INTO work_config_sets (organization_id, kind)
    VALUES (org, 'request_status'), (org, 'request_category');

    INSERT INTO work_config_items (organization_id, set_id, kind, name, color, category, sort_order)
    SELECT org, s.id, s.kind, v.name, v.color, v.category, v.sort_order
    FROM (VALUES
        ('request_status',   'Yeni',                '#3b82f6', 'open',     0),
        ('request_status',   'İnceleniyor',         '#8b5cf6', 'open',     1),
        ('request_status',   'Müşteri bekleniyor',  '#f59e0b', 'pending',  2),
        ('request_status',   'Çözüldü',             '#22c55e', 'resolved', 3),
        ('request_category', 'Soru',                '#3b82f6', NULL,       0),
        ('request_category', 'Hata bildirimi',      '#ef4444', NULL,       1),
        ('request_category', 'Geliştirme isteği',   '#f59e0b', NULL,       2)
    ) AS v (kind, name, color, category, sort_order)
    JOIN work_config_sets s ON s.organization_id = org AND s.kind = v.kind
        AND s.department_id IS NULL AND s.project_id IS NULL;
$$ LANGUAGE sql;

SELECT work_seed_request_config(id) FROM organizations;

-- As in 000258, and the sets of requests.
CREATE OR REPLACE FUNCTION work_seed_config(org BIGINT) RETURNS void AS $$
    INSERT INTO work_config_sets (organization_id, kind)
    VALUES (org, 'status'), (org, 'label'), (org, 'priority');

    INSERT INTO work_config_items (organization_id, set_id, kind, name, color, category, is_default, sort_order)
    SELECT org, s.id, s.kind, v.name, v.color, v.category, v.is_default, v.sort_order
    FROM (VALUES
        ('status',   'Yapılacak',    '#64748b', 'todo',        false, 0),
        ('status',   'Devam ediyor', '#3b82f6', 'in_progress', false, 1),
        ('status',   'İncelemede',   '#8b5cf6', 'in_review',   false, 2),
        ('status',   'Bitti',        '#22c55e', 'done',        false, 3),
        ('status',   'İptal',        '#ef4444', 'cancelled',   false, 4),
        ('priority', 'Acil',         '#ef4444', NULL,          false, 0),
        ('priority', 'Yüksek',       '#f59e0b', NULL,          false, 1),
        ('priority', 'Normal',       '#3b82f6', NULL,          true,  2),
        ('priority', 'Düşük',        '#64748b', NULL,          false, 3)
    ) AS v (kind, name, color, category, is_default, sort_order)
    JOIN work_config_sets s ON s.organization_id = org AND s.kind = v.kind
        AND s.department_id IS NULL AND s.project_id IS NULL;

    SELECT work_seed_request_config(org);
$$ LANGUAGE sql;

-- 2. The requests.
CREATE TABLE work_requests (
    conversation_id BIGINT      PRIMARY KEY,
    organization_id BIGINT      NOT NULL,
    project_id      BIGINT      NOT NULL,
    -- The chosen status. It counts while its category is the state of the
    -- conversation, which the inbox and incoming messages change as well; read
    -- it with work_request_status().
    status_id       BIGINT      NULL,
    category_id     BIGINT      NULL,
    -- Constant: with them in the keys below a status can only be a status.
    status_kind     TEXT        NOT NULL DEFAULT 'request_status',
    category_kind   TEXT        NOT NULL DEFAULT 'request_category',
    linked_by       BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_work_requests_kinds CHECK (status_kind = 'request_status' AND category_kind = 'request_category'),
    CONSTRAINT fk_work_requests_conversation FOREIGN KEY (organization_id, conversation_id)
        REFERENCES conversations (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_requests_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_requests_status FOREIGN KEY (organization_id, status_kind, status_id)
        REFERENCES work_config_items (organization_id, kind, id) ON DELETE SET NULL (status_id),
    CONSTRAINT fk_work_requests_category FOREIGN KEY (organization_id, category_kind, category_id)
        REFERENCES work_config_items (organization_id, kind, id) ON DELETE SET NULL (category_id)
);
CREATE INDEX idx_work_requests_project ON work_requests (organization_id, project_id);
CREATE INDEX idx_work_requests_status ON work_requests (organization_id, status_id) WHERE status_id IS NOT NULL;
CREATE INDEX idx_work_requests_category ON work_requests (organization_id, category_id) WHERE category_id IS NOT NULL;
CREATE TRIGGER trg_work_requests_updated BEFORE UPDATE ON work_requests
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- The status item of a request: the stored one while it fits the state of the
-- conversation, else the first one of that state in the set of the project.
CREATE FUNCTION work_request_status(org BIGINT, project BIGINT, stored BIGINT, conversation_status TEXT) RETURNS BIGINT AS $$
    SELECT i.id FROM work_config_items i
    WHERE i.organization_id = org
      AND i.category = CASE conversation_status WHEN 'open' THEN 'open' WHEN 'pending' THEN 'pending' WHEN 'snoozed' THEN 'pending' ELSE 'resolved' END
      AND i.set_id = (
          SELECT s.id FROM work_config_sets s
          JOIN work_projects p ON p.organization_id = s.organization_id AND p.id = project
          WHERE s.organization_id = org AND s.kind = 'request_status'
            AND (s.project_id = p.id OR s.department_id = p.owner_department_id OR (s.project_id IS NULL AND s.department_id IS NULL))
          ORDER BY s.project_id IS NULL, s.department_id IS NULL
          LIMIT 1)
    ORDER BY i.id IS NOT DISTINCT FROM stored DESC, i.sort_order, i.id
    LIMIT 1
$$ LANGUAGE sql STABLE;

-- 3. What a customer sees in the portal, and the only place that says so.
-- They need the project (TMS-45). There they see their own requests; with the
-- role 'all', on the project or on the account, also those of their company,
-- never those of another one. Without a company it is their own alone.
CREATE VIEW work_portal_visible_requests AS
SELECT pc.organization_id, pc.account_id, r.project_id, r.conversation_id
FROM work_project_customers pc
JOIN work_portal_accounts a ON a.organization_id = pc.organization_id AND a.id = pc.account_id AND a.status = 'active'
JOIN contacts me ON me.organization_id = a.organization_id AND me.id = a.contact_id AND me.deleted_at IS NULL AND NOT me.blocked
JOIN work_requests r ON r.organization_id = pc.organization_id AND r.project_id = pc.project_id
JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id
WHERE pc.accepted_at IS NOT NULL
  AND c.deleted_at IS NULL AND c.merged_into_id IS NULL
  AND (c.contact_id = me.id
       OR ((pc.role = 'all' OR a.role = 'all') AND c.company_id = me.company_id));
