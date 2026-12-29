-- Tasks of the work management module (TMS-22).

-- name: LockWorkConfig :exec
-- Held by a change of any set and by a project that changes its department:
-- no task is written meanwhile. Take it before the lock of a project.
SELECT pg_advisory_xact_lock(hashtextextended('work-config:' || sqlc.arg(organization_id)::bigint::text, 0));

-- name: LockWorkConfigShared :exec
-- Held by a task write: the sets it reads stay as they are.
SELECT pg_advisory_xact_lock_shared(hashtextextended('work-config:' || sqlc.arg(organization_id)::bigint::text, 0));

-- name: CreateWorkTask :one
-- The caller holds the lock of the project, so the next number is free.
-- Deleted tasks count: their numbers are not given again.
INSERT INTO work_tasks (organization_id, project_id, number, parent_id, title, description, status_id, priority_id,
                        assignee_user_id, start_date, due_date, created_by, story_points)
SELECT sqlc.arg(organization_id), sqlc.arg(project_id), COALESCE(MAX(t.number), 0) + 1, sqlc.narg(parent_id)::bigint,
       sqlc.arg(title), sqlc.arg(description), sqlc.arg(status_id), sqlc.arg(priority_id),
       sqlc.narg(assignee_user_id)::bigint, sqlc.narg(start_date)::date, sqlc.narg(due_date)::date, sqlc.narg(created_by)::bigint, sqlc.narg(story_points)::smallint
FROM work_tasks t
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = sqlc.arg(project_id)
RETURNING *;

-- name: GetWorkTaskByUUID :one
SELECT * FROM work_tasks
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid) AND deleted_at IS NULL;

-- name: GetWorkProjectByID :one
SELECT * FROM work_projects
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: WorkProjectHasTasks :one
-- Deleted tasks count: their codes may still be written somewhere.
SELECT EXISTS (
    SELECT 1 FROM work_tasks WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
)::boolean;

-- name: ListWorkTasks :many
-- Newest first, or by sort_field with empty values last. With ids only those
-- tasks; root leaves subtasks out.
SELECT t.id, t.uuid, p.key AS project_key, t.number, t.title, t.start_date, t.due_date, t.story_points, t.version, t.created_at, t.updated_at,
       s.uuid AS status_uuid, s.name AS status_name, s.color AS status_color, s.category AS status_category,
       r.uuid AS priority_uuid, r.name AS priority_name, r.color AS priority_color, r.is_default AS priority_is_default,
       u.uuid AS assignee_uuid, u.name AS assignee_name, u.surname AS assignee_surname,
       a.uuid AS parent_uuid, a.number AS parent_number, a.title AS parent_title,
       (SELECT COUNT(*) FROM work_tasks c
        WHERE c.organization_id = t.organization_id AND c.project_id = t.project_id AND c.parent_id = t.id AND c.deleted_at IS NULL)::bigint AS subtasks,
       (SELECT COUNT(*) FROM work_task_dependencies d
        JOIN work_tasks b ON b.organization_id = d.organization_id AND b.id = d.blocker_id
        JOIN work_config_items bs ON bs.organization_id = b.organization_id AND bs.id = b.status_id
        WHERE d.organization_id = t.organization_id AND d.project_id = t.project_id AND d.blocked_id = t.id
          AND bs.category NOT IN ('done', 'cancelled'))::bigint AS open_blockers
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
JOIN work_config_items s ON s.organization_id = t.organization_id AND s.id = t.status_id
JOIN work_config_items r ON r.organization_id = t.organization_id AND r.id = t.priority_id
LEFT JOIN users u ON u.id = t.assignee_user_id
LEFT JOIN work_tasks a ON a.organization_id = t.organization_id AND a.id = t.parent_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = sqlc.arg(project_id) AND t.deleted_at IS NULL
  AND (sqlc.narg(ids)::bigint[] IS NULL OR t.id = ANY(sqlc.narg(ids)::bigint[]))
  AND (sqlc.arg(search)::text = '' OR strpos(lower(t.title), lower(sqlc.arg(search)::text)) > 0
       OR p.key || '-' || t.number = upper(sqlc.arg(search)::text))
  AND (NOT sqlc.arg(root)::boolean OR t.parent_id IS NULL)
  AND (sqlc.narg(parent)::uuid IS NULL OR a.uuid = sqlc.narg(parent)::uuid)
  AND (sqlc.narg(statuses)::uuid[] IS NULL OR s.uuid = ANY(sqlc.narg(statuses)::uuid[]))
  AND (sqlc.narg(priorities)::uuid[] IS NULL OR r.uuid = ANY(sqlc.narg(priorities)::uuid[]))
  AND (NOT sqlc.arg(by_assignee)::boolean OR u.uuid = ANY(sqlc.narg(assignees)::uuid[])
       OR (sqlc.arg(unassigned)::boolean AND t.assignee_user_id IS NULL))
  AND (sqlc.narg(labels)::uuid[] IS NULL OR EXISTS (
       SELECT 1 FROM work_task_labels tl
       JOIN work_config_items l ON l.organization_id = tl.organization_id AND l.id = tl.label_id
       WHERE tl.organization_id = t.organization_id AND tl.task_id = t.id AND l.uuid = ANY(sqlc.narg(labels)::uuid[])))
ORDER BY
  CASE WHEN NOT sqlc.arg(sort_desc)::boolean THEN CASE sqlc.arg(sort_field)::text
      WHEN 'code' THEN t.number
      WHEN 'status' THEN array_position(ARRAY['todo', 'in_progress', 'in_review', 'done', 'cancelled'], s.category::text) * 100000 + s.sort_order
      WHEN 'priority' THEN r.sort_order
      WHEN 'story_points' THEN t.story_points
      WHEN 'start_date' THEN t.start_date - DATE '1970-01-01'
      WHEN 'due_date' THEN t.due_date - DATE '1970-01-01'
    END END ASC NULLS LAST,
  CASE WHEN sqlc.arg(sort_desc)::boolean THEN CASE sqlc.arg(sort_field)::text
      WHEN 'code' THEN t.number
      WHEN 'status' THEN array_position(ARRAY['todo', 'in_progress', 'in_review', 'done', 'cancelled'], s.category::text) * 100000 + s.sort_order
      WHEN 'priority' THEN r.sort_order
      WHEN 'story_points' THEN t.story_points
      WHEN 'start_date' THEN t.start_date - DATE '1970-01-01'
      WHEN 'due_date' THEN t.due_date - DATE '1970-01-01'
    END END DESC NULLS LAST,
  CASE WHEN NOT sqlc.arg(sort_desc)::boolean THEN CASE sqlc.arg(sort_field)::text
      WHEN 'title' THEN lower(t.title)
      WHEN 'assignee' THEN lower(u.name || ' ' || u.surname)
    END END ASC NULLS LAST,
  CASE WHEN sqlc.arg(sort_desc)::boolean THEN CASE sqlc.arg(sort_field)::text
      WHEN 'title' THEN lower(t.title)
      WHEN 'assignee' THEN lower(u.name || ' ' || u.surname)
    END END DESC NULLS LAST,
  CASE WHEN NOT sqlc.arg(sort_desc)::boolean THEN CASE WHEN sqlc.arg(sort_field)::text = 'updated_at' THEN t.updated_at END END ASC NULLS LAST,
  CASE WHEN sqlc.arg(sort_desc)::boolean THEN CASE WHEN sqlc.arg(sort_field)::text = 'updated_at' THEN t.updated_at END END DESC NULLS LAST,
  t.number DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkTasks :one
-- Same filters as ListWorkTasks.
SELECT COUNT(*)::bigint
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
JOIN work_config_items s ON s.organization_id = t.organization_id AND s.id = t.status_id
JOIN work_config_items r ON r.organization_id = t.organization_id AND r.id = t.priority_id
LEFT JOIN users u ON u.id = t.assignee_user_id
LEFT JOIN work_tasks a ON a.organization_id = t.organization_id AND a.id = t.parent_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = sqlc.arg(project_id) AND t.deleted_at IS NULL
  AND (sqlc.arg(search)::text = '' OR strpos(lower(t.title), lower(sqlc.arg(search)::text)) > 0
       OR p.key || '-' || t.number = upper(sqlc.arg(search)::text))
  AND (NOT sqlc.arg(root)::boolean OR t.parent_id IS NULL)
  AND (sqlc.narg(parent)::uuid IS NULL OR a.uuid = sqlc.narg(parent)::uuid)
  AND (sqlc.narg(statuses)::uuid[] IS NULL OR s.uuid = ANY(sqlc.narg(statuses)::uuid[]))
  AND (sqlc.narg(priorities)::uuid[] IS NULL OR r.uuid = ANY(sqlc.narg(priorities)::uuid[]))
  AND (NOT sqlc.arg(by_assignee)::boolean OR u.uuid = ANY(sqlc.narg(assignees)::uuid[])
       OR (sqlc.arg(unassigned)::boolean AND t.assignee_user_id IS NULL))
  AND (sqlc.narg(labels)::uuid[] IS NULL OR EXISTS (
       SELECT 1 FROM work_task_labels tl
       JOIN work_config_items l ON l.organization_id = tl.organization_id AND l.id = tl.label_id
       WHERE tl.organization_id = t.organization_id AND tl.task_id = t.id AND l.uuid = ANY(sqlc.narg(labels)::uuid[])));

-- name: ListWorkTaskLabels :many
SELECT tl.task_id, i.id, i.uuid, i.name, i.color
FROM work_task_labels tl
JOIN work_config_items i ON i.organization_id = tl.organization_id AND i.id = tl.label_id
WHERE tl.organization_id = sqlc.arg(organization_id) AND tl.task_id = ANY(sqlc.arg(task_ids)::bigint[])
ORDER BY tl.task_id, i.sort_order, i.id;

-- name: SetWorkTaskLabels :exec
-- Makes the labels of the task equal to label_ids.
WITH gone AS (
    DELETE FROM work_task_labels d
    WHERE d.organization_id = sqlc.arg(organization_id) AND d.task_id = sqlc.arg(task_id)
      AND NOT d.label_id = ANY(sqlc.arg(label_ids)::bigint[])
)
INSERT INTO work_task_labels (organization_id, task_id, label_id)
SELECT sqlc.arg(organization_id), sqlc.arg(task_id), unnest(sqlc.arg(label_ids)::bigint[])
ON CONFLICT DO NOTHING;

-- name: UpdateWorkTask :exec
UPDATE work_tasks
SET parent_id = sqlc.narg(parent_id), title = sqlc.arg(title), description = sqlc.arg(description),
    status_id = sqlc.arg(status_id), priority_id = sqlc.arg(priority_id), assignee_user_id = sqlc.narg(assignee_user_id),
    start_date = sqlc.narg(start_date), due_date = sqlc.narg(due_date), story_points = sqlc.narg(story_points), version = version + 1
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: WorkTaskIsBelow :one
-- Whether the task is ancestor or somewhere below it.
WITH RECURSIVE up AS (
    SELECT t.id, t.parent_id FROM work_tasks t
    WHERE t.organization_id = sqlc.arg(organization_id) AND t.id = sqlc.arg(id)
    UNION
    SELECT t.id, t.parent_id FROM work_tasks t JOIN up ON t.id = up.parent_id
    WHERE t.organization_id = sqlc.arg(organization_id)
)
SELECT EXISTS (SELECT 1 FROM up WHERE up.id = sqlc.arg(ancestor)::bigint)::boolean;

-- name: DeleteWorkTaskTree :many
-- The task and everything below it.
WITH RECURSIVE down AS (
    SELECT t.id FROM work_tasks t
    WHERE t.organization_id = sqlc.arg(organization_id) AND t.id = sqlc.arg(id) AND t.deleted_at IS NULL
    UNION
    SELECT t.id FROM work_tasks t JOIN down ON t.parent_id = down.id
    WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = sqlc.arg(project_id) AND t.deleted_at IS NULL
)
UPDATE work_tasks w SET deleted_at = now(), version = w.version + 1
WHERE w.organization_id = sqlc.arg(organization_id) AND w.id IN (SELECT down.id FROM down)
RETURNING w.id, w.uuid;

-- name: WorkProjectsUsingSet :many
-- The projects that follow the set of a department or, without one, the
-- organization: neither they nor their owner department have their own.
SELECT p.id FROM work_projects p
WHERE p.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(department_id)::bigint IS NULL OR p.owner_department_id = sqlc.narg(department_id)::bigint)
  AND NOT EXISTS (
      SELECT 1 FROM work_config_sets c
      WHERE c.organization_id = p.organization_id AND c.kind = sqlc.arg(kind)
        AND (c.project_id = p.id OR (sqlc.narg(department_id)::bigint IS NULL AND c.department_id = p.owner_department_id)))
ORDER BY p.id;

-- name: WorkTaskItemsLeft :many
-- The items tasks of the projects still use although they are not in the set
-- that counts now. Deleted tasks use them too, but are not in tasks.
SELECT i.id, i.uuid, i.name, i.category, COUNT(*) FILTER (WHERE t.deleted_at IS NULL)::bigint AS tasks
FROM work_tasks t
LEFT JOIN work_task_labels tl ON sqlc.arg(kind)::text = 'label' AND tl.organization_id = t.organization_id AND tl.task_id = t.id
JOIN work_config_items i ON i.organization_id = t.organization_id AND i.kind = sqlc.arg(kind)::text
    AND i.id = CASE sqlc.arg(kind)::text WHEN 'status' THEN t.status_id WHEN 'priority' THEN t.priority_id ELSE tl.label_id END
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND NOT i.id = ANY(sqlc.arg(item_ids)::bigint[])
GROUP BY i.id
ORDER BY i.sort_order, i.id;

-- name: MoveWorkTasksToItem :exec
-- Statuses and priorities; labels have their own queries below.
UPDATE work_tasks
SET status_id = CASE WHEN sqlc.arg(kind)::text = 'status' THEN sqlc.arg(to_id)::bigint ELSE status_id END,
    priority_id = CASE WHEN sqlc.arg(kind)::text = 'priority' THEN sqlc.arg(to_id)::bigint ELSE priority_id END,
    version = version + 1
WHERE organization_id = sqlc.arg(organization_id) AND project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND CASE sqlc.arg(kind)::text WHEN 'status' THEN status_id WHEN 'priority' THEN priority_id END = sqlc.arg(from_id)::bigint;

-- name: CopyWorkTaskLabel :exec
INSERT INTO work_task_labels (organization_id, task_id, label_id)
SELECT tl.organization_id, tl.task_id, sqlc.arg(to_id)::bigint
FROM work_task_labels tl
JOIN work_tasks t ON t.organization_id = tl.organization_id AND t.id = tl.task_id
WHERE tl.organization_id = sqlc.arg(organization_id) AND tl.label_id = sqlc.arg(from_id)::bigint
  AND t.project_id = ANY(sqlc.arg(project_ids)::bigint[])
ON CONFLICT DO NOTHING;

-- name: RemoveWorkTaskLabel :exec
DELETE FROM work_task_labels tl
USING work_tasks t
WHERE tl.organization_id = sqlc.arg(organization_id) AND tl.label_id = sqlc.arg(from_id)::bigint
  AND t.organization_id = tl.organization_id AND t.id = tl.task_id AND t.project_id = ANY(sqlc.arg(project_ids)::bigint[]);

-- name: GetWorkTaskLive :one
-- Where a change of a task shows (TMS-17). Deleted tasks are included.
SELECT p.uuid AS project_uuid, parent.uuid AS parent_uuid
FROM work_tasks t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
LEFT JOIN work_tasks parent ON parent.organization_id = t.organization_id AND parent.id = t.parent_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.uuid = sqlc.arg(uuid);

-- name: ListWorkTaskMentions :many
-- People the description mentions (TMS-36).
SELECT m.user_id, u.uuid, u.name, u.surname
FROM work_task_mentions m
JOIN users u ON u.id = m.user_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.task_id = sqlc.arg(task_id)
ORDER BY u.name, u.surname, u.id;

-- name: SetWorkTaskMentions :exec
-- Makes the people the description mentions equal to user_ids.
WITH gone AS (
    DELETE FROM work_task_mentions d
    WHERE d.organization_id = sqlc.arg(organization_id) AND d.task_id = sqlc.arg(task_id)
      AND NOT d.user_id = ANY(sqlc.arg(user_ids)::bigint[])
)
INSERT INTO work_task_mentions (organization_id, task_id, user_id)
SELECT sqlc.arg(organization_id), sqlc.arg(task_id), unnest(sqlc.arg(user_ids)::bigint[])
ON CONFLICT DO NOTHING;

-- name: ListWorkTasksByCode :many
-- keys and numbers are the halves of the codes, pair by pair (TMS-36). The
-- caller checks who may see the tasks.
SELECT t.id, t.uuid, t.project_id, p.key AS project_key, t.number, t.title
FROM (SELECT unnest(sqlc.arg(keys)::text[]) AS key, unnest(sqlc.arg(numbers)::bigint[]) AS number) c
JOIN work_projects p ON p.organization_id = sqlc.arg(organization_id) AND p.key = c.key
JOIN work_tasks t ON t.organization_id = p.organization_id AND t.project_id = p.id AND t.number = c.number
WHERE t.deleted_at IS NULL
ORDER BY p.key, t.number;

-- name: GetWorkTaskDraft :one
-- TMS-37.
SELECT d.state FROM work_task_drafts d
WHERE d.organization_id = sqlc.arg(organization_id) AND d.task_id = sqlc.arg(task_id);

-- name: SaveWorkTaskDraft :execrows
-- No row when the task was deleted meanwhile.
INSERT INTO work_task_drafts (organization_id, task_id, state)
SELECT t.organization_id, t.id, sqlc.arg(state)::bytea FROM work_tasks t
WHERE t.organization_id = sqlc.arg(organization_id) AND t.id = sqlc.arg(task_id) AND t.deleted_at IS NULL
FOR SHARE
ON CONFLICT (organization_id, task_id) DO UPDATE SET state = EXCLUDED.state, updated_at = now();

-- name: DeleteWorkTaskDrafts :exec
DELETE FROM work_task_drafts d
WHERE d.organization_id = sqlc.arg(organization_id) AND d.task_id = ANY(sqlc.arg(task_ids)::bigint[]);
