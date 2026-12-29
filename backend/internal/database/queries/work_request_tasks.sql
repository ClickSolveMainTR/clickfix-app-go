-- The tasks of a request, and where new ones are opened (TMS-51). Every query
-- is scoped by organization_id; who may see a task or a project is decided by
-- the caller.

-- name: AddWorkRequestTask :execrows
INSERT INTO work_request_tasks (organization_id, conversation_id, task_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(conversation_id), sqlc.arg(task_id))
ON CONFLICT DO NOTHING;

-- name: DeleteWorkRequestTask :execrows
DELETE FROM work_request_tasks
WHERE organization_id = sqlc.arg(organization_id) AND conversation_id = sqlc.arg(conversation_id) AND task_id = sqlc.arg(task_id);

-- name: CopyWorkRequestTasks :exec
-- A merge, after the target became a request and before the source is none.
INSERT INTO work_request_tasks (organization_id, conversation_id, task_id, created_at)
SELECT l.organization_id, sqlc.arg(into_id)::bigint, l.task_id, l.created_at
FROM work_request_tasks l
WHERE l.organization_id = sqlc.arg(organization_id) AND l.conversation_id = sqlc.arg(from_id)
ON CONFLICT DO NOTHING;

-- name: ListWorkRequestTasks :many
-- The tasks of a request, in the order they were added.
SELECT k.id, k.uuid, k.project_id, k.number, k.title, p.uuid AS project_uuid, p.key AS project_key, p.name AS project_name,
       s.uuid AS status_uuid, s.name AS status_name, s.color AS status_color, s.category AS status_category
FROM work_request_tasks l
JOIN work_tasks k ON k.organization_id = l.organization_id AND k.id = l.task_id AND k.deleted_at IS NULL
JOIN work_projects p ON p.organization_id = k.organization_id AND p.id = k.project_id
JOIN work_config_items s ON s.organization_id = k.organization_id AND s.id = k.status_id
WHERE l.organization_id = sqlc.arg(organization_id) AND l.conversation_id = sqlc.arg(conversation_id)
ORDER BY l.created_at, l.task_id;

-- name: ListWorkTaskRequests :many
-- The requests of a task. seen: the viewer sees the conversation in the inbox,
-- by the rule of ListWorkRequests.
SELECT c.uuid, c.number, c.subject, r.project_id, p.uuid AS project_uuid, p.key AS project_key, p.name AS project_name,
       s.uuid AS status_uuid, s.name AS status_name, s.color AS status_color, s.category AS status_category,
       (sqlc.arg(see_all)::boolean
        OR c.assignee_user_id IS NOT DISTINCT FROM sqlc.arg(viewer_id)::bigint
        OR COALESCE(c.assignee_team_id = ANY(sqlc.arg(viewer_team_ids)::bigint[]), false)
        OR (c.assignee_user_id IS NULL AND c.assignee_team_id IS NULL)
        OR EXISTS (SELECT 1 FROM conversation_participants vp
                   WHERE vp.organization_id = c.organization_id AND vp.conversation_id = c.id
                     AND vp.user_id = sqlc.arg(viewer_id)::bigint))::boolean AS seen
FROM work_request_tasks l
JOIN work_requests r ON r.organization_id = l.organization_id AND r.conversation_id = l.conversation_id
JOIN work_projects p ON p.organization_id = r.organization_id AND p.id = r.project_id
JOIN conversations c ON c.organization_id = r.organization_id AND c.id = r.conversation_id AND c.deleted_at IS NULL AND c.merged_into_id IS NULL
JOIN work_config_items s ON s.organization_id = r.organization_id AND s.id = work_request_status(r.organization_id, r.project_id, r.status_id, c.status)
WHERE l.organization_id = sqlc.arg(organization_id) AND l.task_id = sqlc.arg(task_id)
ORDER BY c.number;

-- name: ListWorkRequestTargets :many
SELECT t.target_project_id, p.uuid AS target_uuid, p.key AS target_key, p.name AS target_name, (p.archived_at IS NOT NULL)::boolean AS archived,
       i.uuid AS category_uuid, i.name AS category_name, i.color AS category_color,
       d.uuid AS department_uuid, d.name AS department_name, d.color AS department_color
FROM work_request_targets t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.target_project_id
LEFT JOIN work_config_items i ON i.organization_id = t.organization_id AND i.id = t.category_id
LEFT JOIN departments d ON d.organization_id = t.organization_id AND d.id = t.department_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = sqlc.arg(project_id)
ORDER BY t.category_id IS NULL, i.sort_order, lower(d.name), t.id;

-- name: FindWorkRequestTarget :one
-- Where a task of a request is opened: the category counts before the
-- department. Archived projects take no tasks.
SELECT p.id, p.uuid, p.key, p.name, (t.category_id IS NOT NULL)::boolean AS by_category
FROM work_request_targets t
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.target_project_id AND p.archived_at IS NULL
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = sqlc.arg(project_id)
  AND (t.category_id = sqlc.narg(category_id)::bigint OR t.department_id = sqlc.narg(department_id)::bigint)
ORDER BY t.category_id IS NULL
LIMIT 1;

-- name: DeleteWorkRequestTarget :execrows
DELETE FROM work_request_targets
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id)
  AND (category_id = sqlc.narg(category_id)::bigint OR department_id = sqlc.narg(department_id)::bigint);

-- name: AddWorkRequestTarget :exec
INSERT INTO work_request_targets (organization_id, project_id, category_id, department_id, target_project_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.narg(category_id), sqlc.narg(department_id), sqlc.arg(target_project_id));

-- name: DropWorkRequestTargetCategories :exec
-- After the categories that count for the projects changed, before
-- MoveWorkRequestTargetCategories: what has no category of the same name goes,
-- and so does what would come second.
DELETE FROM work_request_targets t
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND NOT t.category_id = ANY(sqlc.arg(item_ids)::bigint[])
  AND NOT EXISTS (
      SELECT 1 FROM work_config_items n
      JOIN work_config_items o ON o.organization_id = n.organization_id AND o.id = t.category_id
      WHERE n.organization_id = t.organization_id AND n.id = ANY(sqlc.arg(item_ids)::bigint[]) AND lower(n.name) = lower(o.name)
        AND NOT EXISTS (SELECT 1 FROM work_request_targets x
                        WHERE x.organization_id = t.organization_id AND x.project_id = t.project_id AND x.category_id = n.id));

-- name: MoveWorkRequestTargetCategories :exec
UPDATE work_request_targets t SET category_id = (
    SELECT n.id FROM work_config_items n
    JOIN work_config_items o ON o.organization_id = n.organization_id AND o.id = t.category_id
    WHERE n.organization_id = t.organization_id AND n.id = ANY(sqlc.arg(item_ids)::bigint[]) AND lower(n.name) = lower(o.name) LIMIT 1)
WHERE t.organization_id = sqlc.arg(organization_id) AND t.project_id = ANY(sqlc.arg(project_ids)::bigint[])
  AND NOT t.category_id = ANY(sqlc.arg(item_ids)::bigint[]);
