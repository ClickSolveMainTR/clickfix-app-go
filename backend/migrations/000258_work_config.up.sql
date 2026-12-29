-- TMS-21: statuses, labels and priorities of the work management module.
--
-- Each kind is one ordered set. A set belongs to the organization (both ids
-- NULL), to a department or to a project, and the nearest one counts:
-- project, then owner department, then organization. A set is inherited as a
-- whole; a scope that customizes it gets its own copy.
--
-- Every organization has all three sets, so there is always one to inherit.

CREATE TABLE work_config_sets (
    id              BIGSERIAL   PRIMARY KEY,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    kind            TEXT        NOT NULL,
    department_id   BIGINT      NULL,
    project_id      BIGINT      NULL,
    version         BIGINT      NOT NULL DEFAULT 1,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_work_config_sets_kind UNIQUE (organization_id, id, kind),
    CONSTRAINT uq_work_config_sets_scope UNIQUE NULLS NOT DISTINCT (organization_id, kind, department_id, project_id),
    CONSTRAINT chk_work_config_sets_kind CHECK (kind IN ('status', 'label', 'priority')),
    CONSTRAINT chk_work_config_sets_scope CHECK (department_id IS NULL OR project_id IS NULL),
    CONSTRAINT fk_work_config_sets_department FOREIGN KEY (organization_id, department_id)
        REFERENCES departments (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_config_sets_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_config_sets_department ON work_config_sets (organization_id, department_id) WHERE department_id IS NOT NULL;
CREATE INDEX idx_work_config_sets_project ON work_config_sets (organization_id, project_id) WHERE project_id IS NOT NULL;
CREATE TRIGGER trg_work_config_sets_updated BEFORE UPDATE ON work_config_sets
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE work_config_items (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL,
    set_id          BIGINT      NOT NULL,
    kind            TEXT        NOT NULL,
    name            VARCHAR(60) NOT NULL,
    color           VARCHAR(7)  NOT NULL,
    -- Statuses only. The first status of a category is the category's default.
    category        TEXT        NULL,
    -- Priorities only: the priority of a new task.
    is_default      BOOLEAN     NOT NULL DEFAULT false,
    -- Order in the set. Priorities go from the most to the least urgent.
    sort_order      INTEGER     NOT NULL,
    -- With kind in the key a task can only point at an item of the right kind (TMS-22).
    CONSTRAINT uq_work_config_items_kind UNIQUE (organization_id, kind, id),
    CONSTRAINT fk_work_config_items_set FOREIGN KEY (organization_id, set_id, kind)
        REFERENCES work_config_sets (organization_id, id, kind) ON DELETE CASCADE,
    CONSTRAINT chk_work_config_items_name CHECK (length(btrim(name)) > 0),
    CONSTRAINT chk_work_config_items_color CHECK (color ~ '^#[0-9a-f]{6}$'),
    CONSTRAINT chk_work_config_items_category CHECK (
        (kind = 'status') = (category IS NOT NULL)
        AND category IN ('todo', 'in_progress', 'in_review', 'done', 'cancelled')),
    CONSTRAINT chk_work_config_items_default CHECK (kind = 'priority' OR NOT is_default),
    -- Checked at commit: two items may swap their names in one save.
    CONSTRAINT ex_work_config_items_name EXCLUDE USING btree (set_id WITH =, lower(name) WITH =) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX idx_work_config_items_set ON work_config_items (organization_id, set_id, sort_order);
CREATE UNIQUE INDEX uq_work_config_items_default ON work_config_items (set_id) WHERE is_default;

-- The sets an organization starts with.
CREATE FUNCTION work_seed_config(org BIGINT) RETURNS void AS $$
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

SELECT work_seed_config(id) FROM organizations;

CREATE FUNCTION organizations_work_config() RETURNS trigger AS $$
BEGIN
    PERFORM work_seed_config(NEW.id);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_organizations_work_config AFTER INSERT ON organizations
    FOR EACH ROW EXECUTE FUNCTION organizations_work_config();
