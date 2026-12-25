-- Data-loss note: which tasks were dispatched is gone.
DROP TRIGGER trg_work_config_items_end_dispatches ON work_config_items;
DROP TRIGGER trg_work_tasks_end_dispatches ON work_tasks;
DROP TABLE work_task_dispatches;
DROP FUNCTION end_work_task_dispatches();
