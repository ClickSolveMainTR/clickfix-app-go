-- TMS-84: data subject requests of employees. Exports name their columns, so
-- that a new column (a secret, somebody else's data) never slips in.

-- name: ListEmployeeSubjects :many
-- Members, and people who left but still have data here. Those who left are
-- found by at least two letters of their name or address, or by uuid.
-- will_close: nothing else needs the account, so an erasure closes it.
WITH traces AS (
    SELECT e.actor_id AS user_id FROM work_audit_events e
    WHERE e.organization_id = sqlc.arg(organization_id)::bigint AND e.actor_type = 'user' AND NOT e.via_support
    UNION SELECT v.actor_user_id FROM activity_events v
    WHERE v.organization_id = sqlc.arg(organization_id)::bigint AND NOT v.payload ? 'via_support'
    UNION SELECT m.sender_user_id FROM messages m WHERE m.organization_id = sqlc.arg(organization_id)::bigint
    UNION SELECT im.sender_id FROM internal_messages im WHERE im.organization_id = sqlc.arg(organization_id)::bigint
    UNION SELECT c.author_user_id FROM work_comments c WHERE c.organization_id = sqlc.arg(organization_id)::bigint
    UNION SELECT t.user_id FROM work_time_entries t WHERE t.organization_id = sqlc.arg(organization_id)::bigint
    UNION SELECT r.user_id FROM work_privacy_reads r WHERE r.organization_id = sqlc.arg(organization_id)::bigint
), people AS (
    SELECT u.id, u.uuid, u.name, u.surname, u.email,
           EXISTS (SELECT 1 FROM organization_members om WHERE om.organization_id = sqlc.arg(organization_id)::bigint AND om.user_id = u.id) AS member
    FROM users u
    WHERE u.deleted_at IS NULL
      AND (sqlc.narg(user_uuid)::uuid IS NULL OR u.uuid = sqlc.narg(user_uuid)::uuid)
      AND (sqlc.arg(q)::text = '' OR u.name || ' ' || u.surname ILIKE '%' || sqlc.arg(q)::text || '%' OR u.email ILIKE '%' || sqlc.arg(q)::text || '%')
)
SELECT p.id, p.uuid, p.name, p.surname, p.email, p.member,
       (NOT EXISTS (SELECT 1 FROM organization_members o WHERE o.user_id = p.id AND o.organization_id <> sqlc.arg(organization_id)::bigint)
        AND NOT EXISTS (SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id = ur.role_id WHERE ur.user_id = p.id))::boolean AS will_close
FROM people p
WHERE p.member OR ((length(sqlc.arg(q)::text) >= 2 OR sqlc.narg(user_uuid)::uuid IS NOT NULL) AND p.id IN (SELECT tr.user_id FROM traces tr))
ORDER BY p.member DESC, p.name, p.surname, p.id
LIMIT sqlc.arg(limit_count);

-- name: CreateEmployeeRequest :one
INSERT INTO data_subject_requests (organization_id, user_id, received_on, requested_by, kind, request_id)
VALUES (sqlc.arg(organization_id), sqlc.arg(user_id)::bigint, sqlc.arg(received_on)::date, sqlc.arg(requested_by), sqlc.arg(kind), sqlc.arg(request_id))
RETURNING *;

-- name: ListEmployeeRequests :many
-- Newest first; with uuid only that request. A deleted account has no name or address here.
SELECT r.uuid, r.kind, r.status, r.object_key, r.received_on, r.created_at, r.completed_at, r.expires_at,
       u.uuid AS user_uuid,
       (CASE WHEN u.deleted_at IS NULL THEN btrim(u.name || ' ' || u.surname) ELSE '' END)::text AS user_name,
       (CASE WHEN u.deleted_at IS NULL THEN u.email ELSE '' END)::text AS user_email,
       COALESCE(btrim(a.name || ' ' || a.surname), '')::text AS requester_name
FROM data_subject_requests r
JOIN users u ON u.id = r.user_id
LEFT JOIN users a ON a.id = r.requested_by
WHERE r.organization_id = sqlc.arg(organization_id) AND (sqlc.narg(uuid)::uuid IS NULL OR r.uuid = sqlc.narg(uuid)::uuid)
ORDER BY r.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountEmployeeRequests :one
SELECT count(*) FROM data_subject_requests WHERE organization_id = sqlc.arg(organization_id) AND user_id IS NOT NULL;

-- name: CancelEmployeeRequest :exec
UPDATE data_subject_requests SET status = 'cancelled', completed_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid);

-- name: ListEmployeeExportFiles :many
SELECT uuid, object_key FROM data_subject_requests
WHERE organization_id = sqlc.arg(organization_id) AND user_id = sqlc.arg(user_id)::bigint AND object_key <> '';

-- name: IsOrganizationMember :one
SELECT EXISTS (SELECT 1 FROM organization_members WHERE organization_id = sqlc.arg(organization_id) AND user_id = sqlc.arg(user_id));

-- name: ExportEmployeeAccount :one
SELECT uuid, name, surname, email, status, locale, created_at, last_login_at FROM users WHERE id = $1;

-- name: ExportEmployeeMembership :many
-- No row once the person has left.
SELECT om.created_at AS member_since, om.skills, om.sip_extension, om.sip_username,
       ARRAY(SELECT r.name FROM organization_member_roles mr JOIN roles r ON r.id = mr.role_id
             WHERE mr.organization_id = om.organization_id AND mr.member_id = om.id ORDER BY r.name)::text[] AS roles
FROM organization_members om
WHERE om.organization_id = sqlc.arg(organization_id) AND om.user_id = sqlc.arg(user_id);

-- name: ExportEmployeeTeams :many
SELECT t.name AS team, m.role, m.created_at
FROM team_members m JOIN teams t ON t.organization_id = m.organization_id AND t.id = m.team_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.user_id = sqlc.arg(user_id) ORDER BY t.name;

-- name: ExportEmployeeWorkRoles :many
SELECT w.object_type, w.relation, w.created_at, w.starts_at, w.expires_at
FROM work_relation_tuples w
WHERE w.organization_id = sqlc.arg(organization_id) AND w.subject_type = 'user' AND w.subject_id = sqlc.arg(user_id) ORDER BY w.id;

-- name: ExportEmployeeProjects :many
SELECT p.key, p.name, m.role, m.created_at, m.starts_at, m.expires_at
FROM work_project_members m JOIN work_projects p ON p.organization_id = m.organization_id AND p.id = m.project_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.user_id = sqlc.arg(user_id) ORDER BY p.key;

-- name: ExportEmployeeTasks :many
-- Tasks the person has or opened. The description only when they opened it.
SELECT t.id, t.uuid, p.key AS project_key, t.number, t.title,
       (CASE WHEN t.created_by = sqlc.arg(user_id)::bigint THEN t.description ELSE '' END)::text AS description,
       COALESCE(t.assignee_user_id = sqlc.arg(user_id)::bigint, false)::boolean AS assigned,
       COALESCE(t.created_by = sqlc.arg(user_id)::bigint, false)::boolean AS created,
       t.start_date, t.due_date, t.created_at, t.deleted_at
FROM work_tasks t JOIN work_projects p ON p.organization_id = t.organization_id AND p.id = t.project_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.id > sqlc.arg(after_id)
  AND (t.assignee_user_id = sqlc.arg(user_id)::bigint OR t.created_by = sqlc.arg(user_id)::bigint)
ORDER BY t.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeSprints :many
SELECT s.uuid, s.name, s.goal, s.start_date, s.end_date, s.created_at FROM work_sprints s
WHERE s.organization_id = sqlc.arg(organization_id) AND s.created_by = sqlc.arg(user_id)::bigint ORDER BY s.id;

-- name: ExportEmployeeMilestones :many
SELECT m.uuid, m.name, m.description, m.due_date, m.created_at FROM work_milestones m
WHERE m.organization_id = sqlc.arg(organization_id) AND m.created_by = sqlc.arg(user_id)::bigint ORDER BY m.id;

-- name: ExportEmployeeGoals :many
SELECT g.uuid, g.name, g.description, g.due_date, g.created_at FROM work_goals g
WHERE g.organization_id = sqlc.arg(organization_id) AND g.created_by = sqlc.arg(user_id)::bigint ORDER BY g.id;

-- name: ExportEmployeePages :many
-- What the person wrote in notes and wikis: every version they saved. Own notes
-- end with the membership.
SELECT v.id, p.uuid, (CASE WHEN p.owner_user_id IS NOT NULL THEN 'personal' WHEN p.project_id IS NOT NULL THEN 'project' ELSE 'department' END)::text AS scope,
       v.version, v.title, v.body, v.created_at, p.deleted_at
FROM work_page_versions v JOIN work_pages p ON p.organization_id = v.organization_id AND p.id = v.page_id
WHERE v.organization_id = sqlc.arg(organization_id) AND v.saved_by = sqlc.arg(user_id)::bigint
  AND v.id > sqlc.arg(after_id)
ORDER BY v.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeAutomations :many
SELECT r.uuid, r.name, r.trigger_event, r.conditions, r.actions, r.enabled, r.created_at FROM automation_rules r
WHERE r.organization_id = sqlc.arg(organization_id) AND r.created_by = sqlc.arg(user_id)::bigint AND r.trigger_event LIKE 'work.%' ORDER BY r.id;

-- name: ExportEmployeeComments :many
SELECT c.id, c.uuid, t.uuid AS task_uuid, c.body, c.created_at, c.edited_at,
       ARRAY(SELECT e.previous_body FROM work_comment_edits e WHERE e.organization_id = c.organization_id AND e.comment_id = c.id ORDER BY e.id)::text[] AS previous_bodies
FROM work_comments c JOIN work_tasks t ON t.organization_id = c.organization_id AND t.id = c.task_id
WHERE c.organization_id = sqlc.arg(organization_id) AND c.author_user_id = sqlc.arg(user_id)::bigint AND c.id > sqlc.arg(after_id)
ORDER BY c.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeMentions :many
SELECT c.id, c.uuid AS comment_uuid, c.created_at
FROM work_comment_mentions m JOIN work_comments c ON c.organization_id = m.organization_id AND c.id = m.comment_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.user_id = sqlc.arg(user_id) AND c.id > sqlc.arg(after_id)
ORDER BY c.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeTaskMentions :many
SELECT t.id, t.uuid AS task_uuid
FROM work_task_mentions m JOIN work_tasks t ON t.organization_id = m.organization_id AND t.id = m.task_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.user_id = sqlc.arg(user_id) AND t.id > sqlc.arg(after_id)
ORDER BY t.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeTime :many
SELECT e.id, e.uuid, t.uuid AS task_uuid, e.started_at, e.ended_at, e.note, e.manual
FROM work_time_entries e JOIN work_tasks t ON t.organization_id = e.organization_id AND t.id = e.task_id
WHERE e.organization_id = sqlc.arg(organization_id) AND e.user_id = sqlc.arg(user_id) AND e.id > sqlc.arg(after_id)
ORDER BY e.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeViews :many
SELECT v.uuid, v.name, v.filters::text AS filters, v.created_at FROM work_task_views v
WHERE v.organization_id = sqlc.arg(organization_id) AND v.owner_user_id = sqlc.arg(user_id)::bigint ORDER BY v.id;

-- name: ExportEmployeeChat :many
-- Only what the person wrote.
SELECT m.id, m.uuid, h.uuid AS thread_uuid, m.body, m.is_ai, m.created_at, m.edited_at, m.deleted_at
FROM internal_messages m JOIN internal_threads h ON h.organization_id = m.organization_id AND h.id = m.thread_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.sender_id = sqlc.arg(user_id) AND m.id > sqlc.arg(after_id)
ORDER BY m.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeCustomerMessages :many
-- Only what the person wrote, without the customer or the addresses.
SELECT m.id, m.uuid, c.uuid AS conversation_uuid, m.content, m.private, m.created_at, m.edited_at, m.deleted_at
FROM messages m JOIN conversations c ON c.organization_id = m.organization_id AND c.id = m.conversation_id
WHERE m.organization_id = sqlc.arg(organization_id) AND m.sender_user_id = sqlc.arg(user_id)::bigint AND m.id > sqlc.arg(after_id)
ORDER BY m.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeAccessRequests :many
SELECT r.uuid, r.project_uuid, r.role, r.duration_days, r.reason, r.status, r.created_at, r.decided_at, r.decision_reason, r.granted_role
FROM work_access_requests r
WHERE r.organization_id = sqlc.arg(organization_id) AND r.user_id = sqlc.arg(user_id) ORDER BY r.id;

-- name: ExportEmployeeAccessReviews :many
-- Reviews of the person's access, and the ones they did, without the names of
-- the others.
SELECT v.period, (p.user_id = sqlc.arg(user_id)::bigint)::boolean AS about_the_person, (p.reviewed_by IS NOT DISTINCT FROM sqlc.arg(user_id)::bigint)::boolean AS by_the_person, p.reviewed_at
FROM work_access_review_people p JOIN work_access_reviews v ON v.organization_id = p.organization_id AND v.id = p.review_id
WHERE p.organization_id = sqlc.arg(organization_id) AND sqlc.arg(user_id)::bigint IN (p.user_id, p.reviewed_by) ORDER BY v.id, p.user_id;

-- name: ExportEmployeeBreakGlass :many
SELECT b.uuid, b.reason, b.starts_at, b.expires_at, b.revoked_at FROM work_break_glass b
WHERE b.organization_id = sqlc.arg(organization_id) AND b.user_id = sqlc.arg(user_id) ORDER BY b.id;

-- name: ExportEmployeeChatReviews :many
-- Reviews of a channel the person asked for or decided on. The reason of a
-- request is only in it when it is theirs.
SELECT k.uuid, (k.requested_by = sqlc.arg(user_id)::bigint)::boolean AS by_the_person, k.range_from, k.range_to, k.status,
       (CASE WHEN k.requested_by = sqlc.arg(user_id)::bigint THEN k.reason ELSE '' END)::text AS reason,
       (CASE WHEN k.decided_by = sqlc.arg(user_id)::bigint THEN COALESCE(k.decision_reason, '') ELSE '' END)::text AS decision_reason,
       k.created_at, k.decided_at, k.expires_at, k.revoked_at
FROM work_chat_reviews k
WHERE k.organization_id = sqlc.arg(organization_id) AND sqlc.arg(user_id)::bigint IN (k.requested_by, k.decided_by, k.revoked_by) ORDER BY k.id;

-- name: ExportEmployeePrivacyReads :many
SELECT n.uuid AS notice_uuid, n.version, n.title, r.read_at
FROM work_privacy_reads r JOIN work_privacy_notices n ON n.organization_id = r.organization_id AND n.id = r.notice_id
WHERE r.organization_id = sqlc.arg(organization_id) AND r.user_id = sqlc.arg(user_id)::bigint ORDER BY r.read_at;

-- name: ExportEmployeeAudit :many
SELECT e.id, e.action, e.resource, e.resource_uuid, e.client, e.created_at FROM work_audit_events e
WHERE e.organization_id = sqlc.arg(organization_id) AND e.actor_type = 'user' AND e.actor_id = sqlc.arg(user_id)::bigint AND e.id > sqlc.arg(after_id)
ORDER BY e.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeActivity :many
SELECT v.id, v.action, v.resource, v.resource_uuid, v.ip_address, v.user_agent, v.created_at FROM activity_events v
WHERE v.organization_id = sqlc.arg(organization_id)::bigint AND v.actor_user_id = sqlc.arg(user_id)::bigint AND v.id > sqlc.arg(after_id)
ORDER BY v.id LIMIT sqlc.arg(limit_count);

-- name: ExportEmployeeFiles :many
-- Files that may leave the server: clean, or never scanned by choice.
SELECT a.id, a.uuid, a.filename, a.content_type, a.size_bytes, a.sha256, a.object_key, a.created_at FROM attachments a
WHERE a.organization_id = sqlc.arg(organization_id) AND a.uploaded_by = sqlc.arg(user_id)::bigint
  AND a.deleted_at IS NULL AND a.object_key <> '' AND a.scan_status IN ('clean', 'skipped')
ORDER BY a.id;

-- name: EraseEmployeeWorkData :exec
-- What belongs to the person alone goes; free text about them is emptied. The
-- hours stay, and so does everything they wrote for the organization.
WITH views AS (DELETE FROM work_task_views v WHERE v.organization_id = sqlc.arg(organization_id)::bigint AND v.owner_user_id = sqlc.arg(user_id)::bigint),
     mentions AS (DELETE FROM work_comment_mentions m WHERE m.organization_id = sqlc.arg(organization_id)::bigint AND m.user_id = sqlc.arg(user_id)::bigint),
     task_mentions AS (DELETE FROM work_task_mentions k WHERE k.organization_id = sqlc.arg(organization_id)::bigint AND k.user_id = sqlc.arg(user_id)::bigint),
     reads AS (DELETE FROM work_channel_reads r WHERE r.organization_id = sqlc.arg(organization_id)::bigint AND r.user_id = sqlc.arg(user_id)::bigint),
     requests AS (DELETE FROM work_access_requests q WHERE q.organization_id = sqlc.arg(organization_id)::bigint AND q.user_id = sqlc.arg(user_id)::bigint),
     notices AS (DELETE FROM notifications n WHERE n.organization_id = sqlc.arg(organization_id)::bigint AND n.user_id = sqlc.arg(user_id)::bigint),
     glass AS (UPDATE work_break_glass b SET reason = 'Silindi (KVKK)' WHERE b.organization_id = sqlc.arg(organization_id)::bigint AND b.user_id = sqlc.arg(user_id)::bigint),
     chats AS (UPDATE work_chat_reviews k SET reason = CASE WHEN k.requested_by = sqlc.arg(user_id)::bigint THEN 'Silindi (KVKK)' ELSE k.reason END,
         decision_reason = CASE WHEN k.decided_by = sqlc.arg(user_id)::bigint AND k.decision_reason IS NOT NULL THEN 'Silindi (KVKK)' ELSE k.decision_reason END
         WHERE k.organization_id = sqlc.arg(organization_id)::bigint AND sqlc.arg(user_id)::bigint IN (k.requested_by, k.decided_by)),
     hours AS (UPDATE work_time_entries e SET note = '' WHERE e.organization_id = sqlc.arg(organization_id)::bigint AND e.user_id = sqlc.arg(user_id)::bigint AND e.note <> '')
UPDATE activity_events a SET payload = '{}', ip_address = NULL, user_agent = NULL
WHERE a.organization_id = sqlc.arg(organization_id)::bigint AND a.actor_user_id = sqlc.arg(user_id)::bigint;

-- name: CloseErasedAccount :execrows
-- Closes the account when nothing else needs it: no membership anywhere, no
-- rights on the platform. The hourly account purge anonymizes it when due.
UPDATE users SET status = 'disabled', deactivated_at = COALESCE(deactivated_at, now()),
    deletion_due_at = COALESCE(deletion_due_at, sqlc.arg(due_at)::timestamptz)
WHERE users.id = sqlc.arg(user_id) AND users.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM organization_members om WHERE om.user_id = users.id)
  AND NOT EXISTS (SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id = ur.role_id WHERE ur.user_id = users.id);
