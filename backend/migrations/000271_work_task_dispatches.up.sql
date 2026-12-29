-- TMS-61: a task dispatched to another department.
--
-- While a row is open the members of the department see and work on that one
-- task, not on the rest of its project. The access queries read the open rows
-- here; nothing is written to work_relation_tuples. Rows stay as history.
CREATE TABLE work_task_dispatches (
    id              BIGSERIAL   PRIMARY KEY,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    task_id         BIGINT      NOT NULL,
    department_id   BIGINT      NOT NULL,
    dispatched_by   BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at        TIMESTAMPTZ NULL,
    end_reason      TEXT        NULL CHECK (end_reason IN ('closed', 'deleted', 'withdrawn')),
    ended_by        BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT chk_work_task_dispatches_end CHECK ((ended_at IS NULL) = (end_reason IS NULL)),
    CONSTRAINT fk_work_task_dispatches_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_task_dispatches_department FOREIGN KEY (organization_id, department_id)
        REFERENCES departments (organization_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_work_task_dispatches_open ON work_task_dispatches (organization_id, task_id, department_id)
    WHERE ended_at IS NULL;
CREATE INDEX idx_work_task_dispatches_department ON work_task_dispatches (organization_id, department_id)
    WHERE ended_at IS NULL;

CREATE CONSTRAINT TRIGGER trg_work_task_dispatches_authz_version
    AFTER INSERT OR UPDATE OF ended_at OR DELETE ON work_task_dispatches
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();

-- A task that is closed or deleted ends its dispatches for good, whatever
-- closed it: a change of the task, a new list of statuses that moves it, or
-- its status becoming one of a closed category.
CREATE FUNCTION end_work_task_dispatches() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'work_config_items' THEN
        UPDATE work_task_dispatches d SET ended_at = now(), end_reason = 'closed'
        FROM work_tasks t
        WHERE t.organization_id = NEW.organization_id AND t.status_id = NEW.id
          AND d.organization_id = t.organization_id AND d.task_id = t.id AND d.ended_at IS NULL;
    ELSIF NEW.deleted_at IS NOT NULL THEN
        UPDATE work_task_dispatches SET ended_at = now(), end_reason = 'deleted'
        WHERE organization_id = NEW.organization_id AND task_id = NEW.id AND ended_at IS NULL;
    ELSE
        UPDATE work_task_dispatches d SET ended_at = now(), end_reason = 'closed'
        FROM work_config_items i
        WHERE i.organization_id = NEW.organization_id AND i.id = NEW.status_id AND i.category IN ('done', 'cancelled')
          AND d.organization_id = NEW.organization_id AND d.task_id = NEW.id AND d.ended_at IS NULL;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER trg_work_tasks_end_dispatches AFTER UPDATE OF status_id, deleted_at ON work_tasks FOR EACH ROW
    WHEN (OLD.status_id <> NEW.status_id OR (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL))
    EXECUTE FUNCTION end_work_task_dispatches();
CREATE TRIGGER trg_work_config_items_end_dispatches AFTER UPDATE OF category ON work_config_items FOR EACH ROW
    WHEN (OLD.category IS DISTINCT FROM NEW.category AND NEW.category IN ('done', 'cancelled'))
    EXECUTE FUNCTION end_work_task_dispatches();
