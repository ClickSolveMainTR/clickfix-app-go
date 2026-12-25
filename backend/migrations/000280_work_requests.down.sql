-- Data-loss note: drops which conversations belong to a project, and the
-- request statuses and categories. The conversations stay.
DROP VIEW IF EXISTS work_portal_visible_requests;
DROP TABLE IF EXISTS work_requests;
DROP FUNCTION IF EXISTS work_request_status(BIGINT, BIGINT, BIGINT, TEXT);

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
$$ LANGUAGE sql;
DROP FUNCTION IF EXISTS work_seed_request_config(BIGINT);

DELETE FROM work_config_sets WHERE kind IN ('request_status', 'request_category');
ALTER TABLE work_config_items DROP CONSTRAINT chk_work_config_items_category;
ALTER TABLE work_config_items ADD CONSTRAINT chk_work_config_items_category CHECK (
    (kind = 'status') = (category IS NOT NULL)
    AND category IN ('todo', 'in_progress', 'in_review', 'done', 'cancelled'));
ALTER TABLE work_config_sets DROP CONSTRAINT chk_work_config_sets_kind;
ALTER TABLE work_config_sets ADD CONSTRAINT chk_work_config_sets_kind CHECK (kind IN ('status', 'label', 'priority'));
