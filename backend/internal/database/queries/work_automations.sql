-- Automation rules of projects and departments (TMS-28). They live in the
-- tables of the automation engine; its own queries leave work.* triggers out.

-- name: CreateWorkAutomation :one
INSERT INTO automation_rules (organization_id, created_by, name, trigger_event, conditions, actions, enabled, work_department_id, work_project_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(created_by), sqlc.arg(name), sqlc.arg(trigger_event), sqlc.arg(conditions), sqlc.arg(actions), sqlc.arg(enabled),
        sqlc.narg(work_department_id), sqlc.narg(work_project_id))
RETURNING *;

-- name: GetWorkAutomation :one
SELECT * FROM automation_rules
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid) AND trigger_event LIKE 'work.%';

-- name: CountWorkAutomations :one
SELECT count(*) FROM automation_rules
WHERE organization_id = sqlc.arg(organization_id)
  AND (work_department_id = sqlc.narg(work_department_id)::bigint OR work_project_id = sqlc.narg(work_project_id)::bigint);

-- name: ListWorkAutomations :many
-- The rules of a department, or those that count for a project: its own and
-- those of its owner department.
SELECT sqlc.embed(r), u.uuid AS owner_uuid, u.name AS owner_name, u.surname AS owner_surname,
       d.uuid AS department_uuid, d.name AS department_name, p.uuid AS project_uuid, p.name AS project_name
FROM automation_rules r
JOIN users u ON u.id = r.created_by
LEFT JOIN departments d ON d.organization_id = r.organization_id AND d.id = r.work_department_id
LEFT JOIN work_projects p ON p.organization_id = r.organization_id AND p.id = r.work_project_id
WHERE r.organization_id = sqlc.arg(organization_id)
  AND (r.work_department_id = sqlc.narg(work_department_id)::bigint OR r.work_project_id = sqlc.narg(work_project_id)::bigint)
ORDER BY r.work_department_id NULLS FIRST, r.id;

-- name: MatchWorkAutomations :many
SELECT * FROM automation_rules
WHERE organization_id = sqlc.arg(organization_id) AND enabled AND trigger_event = ANY(sqlc.arg(triggers)::text[])
  AND (work_department_id = sqlc.arg(department_id)::bigint OR work_project_id = sqlc.arg(project_id)::bigint)
ORDER BY id;

-- name: UpdateWorkAutomation :execrows
UPDATE automation_rules
SET created_by = sqlc.arg(created_by), name = sqlc.arg(name), trigger_event = sqlc.arg(trigger_event),
    conditions = sqlc.arg(conditions), actions = sqlc.arg(actions), enabled = sqlc.arg(enabled)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: SetWorkAutomationEnabled :execrows
UPDATE automation_rules SET enabled = sqlc.arg(enabled)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND enabled <> sqlc.arg(enabled);

-- name: DeleteWorkAutomation :execrows
DELETE FROM automation_rules WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: GetWorkAutomationExecution :one
SELECT * FROM automation_executions
WHERE organization_id = sqlc.arg(organization_id) AND rule_id = sqlc.arg(rule_id) AND event_id = sqlc.arg(event_id) AND work_task_id = sqlc.arg(work_task_id)::bigint;

-- name: ClaimWorkAutomationExecution :one
-- As ClaimAutomationExecution: a finished one is not claimed again.
INSERT INTO automation_executions (organization_id, rule_id, event_id, work_task_id, matched, status)
VALUES (sqlc.arg(organization_id), sqlc.arg(rule_id), sqlc.arg(event_id), sqlc.arg(work_task_id)::bigint, true, 'running')
ON CONFLICT (organization_id, rule_id, event_id, work_task_id) DO UPDATE SET status = 'running', lease_until = now() + interval '2 minutes'
WHERE automation_executions.status = 'failed' OR (automation_executions.status = 'running' AND automation_executions.lease_until < now())
RETURNING *;

-- name: ListWorkAutomationRuns :many
SELECT e.uuid, e.status, e.error, e.created_at, sqlc.embed(t), p.key AS project_key
FROM automation_executions e
JOIN work_tasks t ON t.organization_id = e.organization_id AND t.id = e.work_task_id
JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
WHERE e.organization_id = sqlc.arg(organization_id) AND e.rule_id = sqlc.arg(rule_id)
ORDER BY e.id DESC
LIMIT sqlc.arg(limit_count);

-- name: ListWorkAutomationPeople :many
-- The members among the people that rules name.
SELECT u.uuid, u.name, u.surname FROM users u
WHERE u.uuid = ANY(sqlc.arg(user_uuids)::uuid[])
  AND EXISTS (SELECT 1 FROM organization_members m WHERE m.organization_id = sqlc.arg(organization_id) AND m.user_id = u.id)
ORDER BY u.id;
