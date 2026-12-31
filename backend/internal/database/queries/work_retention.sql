-- Retention of work management and its destruction job (TMS-83). A period
-- counts back from at (the start of a run); a NULL period matches nothing,
-- because at - NULL is NULL.

-- name: GetWorkRetentionPolicy :one
SELECT * FROM work_retention_policies WHERE organization_id = sqlc.arg(organization_id);

-- name: LockWorkRetentionPolicy :one
SELECT * FROM work_retention_policies WHERE organization_id = sqlc.arg(organization_id) FOR UPDATE;

-- name: CreateWorkRetentionPolicy :exec
INSERT INTO work_retention_policies (organization_id) VALUES (sqlc.arg(organization_id))
ON CONFLICT (organization_id) DO NOTHING;

-- name: SaveWorkRetentionPolicy :one
UPDATE work_retention_policies
SET deleted_task_days = sqlc.narg(deleted_task_days), time_entry_days = sqlc.narg(time_entry_days),
    access_record_days = sqlc.narg(access_record_days), channel_message_days = sqlc.narg(channel_message_days),
    departed_member_days = sqlc.narg(departed_member_days),
    next_run_at = sqlc.narg(next_run_at), notified_at = sqlc.narg(notified_at)
WHERE organization_id = sqlc.arg(organization_id)
RETURNING *;

-- name: CountWorkRetentionDue :one
-- What a run at that time would destroy.
SELECT
    (SELECT count(*) FROM work_tasks t WHERE t.organization_id = sqlc.arg(organization_id) AND t.purged_at IS NULL
        AND t.deleted_at < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(deleted_task_days)::int))::bigint AS deleted_tasks,
    (SELECT count(*) FROM attachments a WHERE a.organization_id = sqlc.arg(organization_id) AND a.owner_type = 'work_task' AND a.object_key <> ''
        AND (a.deleted_at < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(deleted_task_days)::int)
            OR EXISTS (SELECT 1 FROM work_tasks t WHERE t.organization_id = a.organization_id AND t.uuid = a.owner_id
                AND t.deleted_at < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(deleted_task_days)::int))))::bigint AS task_files,
    (SELECT count(*) FROM work_time_entries e WHERE e.organization_id = sqlc.arg(organization_id)
        AND e.ended_at < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(time_entry_days)::int))::bigint AS time_entries,
    ((SELECT count(*) FROM work_access_requests r WHERE r.organization_id = sqlc.arg(organization_id)
        AND GREATEST(r.decided_at, r.expires_at) < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(access_record_days)::int))
     + (SELECT count(*) FROM work_break_glass b WHERE b.organization_id = sqlc.arg(organization_id)
        AND (b.revoked_at IS NOT NULL OR b.expiry_recorded_at IS NOT NULL)
        AND b.expires_at < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(access_record_days)::int))
     + (SELECT count(*) FROM work_access_reviews v WHERE v.organization_id = sqlc.arg(organization_id)
        AND v.due_at < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(access_record_days)::int)
        AND (EXISTS (SELECT 1 FROM work_access_reviews n WHERE n.organization_id = v.organization_id AND n.period > v.period)
            OR NOT EXISTS (SELECT 1 FROM work_access_review_people p WHERE p.organization_id = v.organization_id AND p.review_id = v.id AND p.reviewed_at IS NULL)))
     + (SELECT count(*) FROM work_chat_reviews k WHERE k.organization_id = sqlc.arg(organization_id)
        AND COALESCE(GREATEST(k.decided_at, k.expires_at), k.created_at) < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(access_record_days)::int)))::bigint AS access_records,
    (SELECT count(*) FROM internal_messages m JOIN internal_threads h ON h.organization_id = m.organization_id AND h.id = m.thread_id AND h.kind = 'channel'
        WHERE m.organization_id = sqlc.arg(organization_id)
        AND m.created_at < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(channel_message_days)::int)
        AND NOT (m.deleted_at IS NOT NULL AND EXISTS (SELECT 1 FROM internal_messages c WHERE c.organization_id = m.organization_id AND c.parent_id = m.id AND c.created_at >= sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(channel_message_days)::int))))::bigint AS channel_messages,
    (SELECT count(*) FROM work_departures d WHERE d.organization_id = sqlc.arg(organization_id)
        AND d.left_at < sqlc.arg(at)::timestamptz - make_interval(days => sqlc.narg(departed_member_days)::int))::bigint AS departed_members;

-- name: ListWorkDestructionReports :many
SELECT * FROM work_destruction_reports
WHERE organization_id = sqlc.arg(organization_id)
ORDER BY id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkDestructionReports :one
SELECT count(*)::bigint FROM work_destruction_reports WHERE organization_id = sqlc.arg(organization_id);

-- name: WorkRetentionToNotify :many
-- Platform-wide worker: runs in the next seven days nobody was told about.
SELECT organization_id FROM work_retention_policies
WHERE notified_at IS NULL AND next_run_at <= now() + INTERVAL '7 days'
ORDER BY organization_id;

-- name: NotifyWorkRetention :one
-- The run is at least seven days away from the notice.
UPDATE work_retention_policies
SET notified_at = now(), next_run_at = GREATEST(next_run_at, sqlc.arg(earliest)::timestamptz)
WHERE organization_id = sqlc.arg(organization_id) AND notified_at IS NULL AND next_run_at IS NOT NULL
RETURNING *;

-- name: WorkRetentionDue :many
-- Platform-wide worker: announced runs whose day has come, and unfinished ones.
SELECT p.organization_id FROM work_retention_policies p
WHERE p.notified_at IS NOT NULL AND p.next_run_at <= now()
UNION
SELECT r.organization_id FROM work_destruction_reports r WHERE r.finished_at IS NULL
ORDER BY organization_id;

-- name: OpenWorkDestructionReport :one
SELECT * FROM work_destruction_reports
WHERE organization_id = sqlc.arg(organization_id) AND finished_at IS NULL;

-- name: LockWorkDestructionReport :one
-- One batch at a time. No row: another worker finished the run.
SELECT id FROM work_destruction_reports
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND finished_at IS NULL
FOR UPDATE;

-- name: StartWorkDestructionReport :one
INSERT INTO work_destruction_reports (organization_id, deleted_task_days, time_entry_days, access_record_days, channel_message_days, departed_member_days)
SELECT p.organization_id, p.deleted_task_days, p.time_entry_days, p.access_record_days, p.channel_message_days, p.departed_member_days
FROM work_retention_policies p
WHERE p.organization_id = sqlc.arg(organization_id) AND p.notified_at IS NOT NULL AND p.next_run_at <= now()
RETURNING *;

-- name: AddWorkDestroyed :exec
UPDATE work_destruction_reports
SET deleted_tasks = deleted_tasks + sqlc.arg(deleted_tasks), task_files = task_files + sqlc.arg(task_files),
    time_entries = time_entries + sqlc.arg(time_entries), access_records = access_records + sqlc.arg(access_records),
    channel_messages = channel_messages + sqlc.arg(channel_messages), departed_members = departed_members + sqlc.arg(departed_members)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: FinishWorkDestructionReport :one
UPDATE work_destruction_reports SET finished_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: ScheduleNextWorkRetention :exec
-- Not when a change of the periods has already chosen another day.
UPDATE work_retention_policies SET next_run_at = sqlc.arg(next_run_at)::timestamptz, notified_at = NULL
WHERE organization_id = sqlc.arg(organization_id) AND next_run_at <= sqlc.arg(started_at)::timestamptz;

-- name: WorkRetentionFiles :many
-- Files of tasks that were deleted, alone or with their task.
SELECT a.* FROM attachments a
WHERE a.organization_id = sqlc.arg(organization_id) AND a.owner_type = 'work_task' AND a.object_key <> ''
  AND (a.deleted_at < sqlc.arg(before)::timestamptz
    OR EXISTS (SELECT 1 FROM work_tasks t WHERE t.organization_id = a.organization_id AND t.uuid = a.owner_id AND t.deleted_at < sqlc.arg(before)::timestamptz))
ORDER BY a.id LIMIT sqlc.arg(limit_count);

-- name: PurgeWorkTasks :execrows
-- Empties deleted tasks. Their rows keep the number.
WITH due AS (
    SELECT t.id FROM work_tasks t
    WHERE t.organization_id = sqlc.arg(organization_id) AND t.purged_at IS NULL AND t.deleted_at < sqlc.arg(before)::timestamptz
    ORDER BY t.id LIMIT sqlc.arg(limit_count) FOR UPDATE
), comments AS (
    DELETE FROM work_comments c WHERE c.organization_id = sqlc.arg(organization_id) AND c.task_id IN (SELECT due.id FROM due)
), entries AS (
    DELETE FROM work_time_entries e WHERE e.organization_id = sqlc.arg(organization_id) AND e.task_id IN (SELECT due.id FROM due)
), labels AS (
    DELETE FROM work_task_labels l WHERE l.organization_id = sqlc.arg(organization_id) AND l.task_id IN (SELECT due.id FROM due)
), dispatches AS (
    UPDATE work_task_dispatches d SET dispatched_by = NULL, ended_by = NULL
    WHERE d.organization_id = sqlc.arg(organization_id) AND d.task_id IN (SELECT due.id FROM due)
)
UPDATE work_tasks w
SET title = '-', description = '', assignee_user_id = NULL, created_by = NULL, purged_at = now()
WHERE w.organization_id = sqlc.arg(organization_id) AND w.id IN (SELECT due.id FROM due);

-- name: PurgeWorkTimeEntries :execrows
DELETE FROM work_time_entries x
WHERE x.organization_id = sqlc.arg(organization_id) AND x.id IN (
    SELECT e.id FROM work_time_entries e
    WHERE e.organization_id = sqlc.arg(organization_id) AND e.ended_at < sqlc.arg(before)::timestamptz
    ORDER BY e.id LIMIT sqlc.arg(limit_count));

-- name: PurgeWorkAccessRequests :execrows
-- Decided ones, once the access they gave has ended too.
DELETE FROM work_access_requests x
WHERE x.organization_id = sqlc.arg(organization_id) AND x.id IN (
    SELECT r.id FROM work_access_requests r
    WHERE r.organization_id = sqlc.arg(organization_id) AND GREATEST(r.decided_at, r.expires_at) < sqlc.arg(before)::timestamptz
    ORDER BY r.id LIMIT sqlc.arg(limit_count));

-- name: PurgeWorkBreakGlass :execrows
-- Only what the audit log already says has ended.
DELETE FROM work_break_glass x
WHERE x.organization_id = sqlc.arg(organization_id) AND x.id IN (
    SELECT b.id FROM work_break_glass b
    WHERE b.organization_id = sqlc.arg(organization_id) AND (b.revoked_at IS NOT NULL OR b.expiry_recorded_at IS NOT NULL)
      AND b.expires_at < sqlc.arg(before)::timestamptz
    ORDER BY b.id LIMIT sqlc.arg(limit_count));

-- name: ScrubWorkChannelRoots :execrows
-- An old message with newer replies loses its text and stays as the place
-- the replies hang on; deleting it would delete them too.
UPDATE internal_messages x SET body = '', deleted_at = now()
WHERE x.organization_id = sqlc.arg(organization_id) AND x.id IN (
    SELECT m.id FROM internal_messages m
    JOIN internal_threads h ON h.organization_id = m.organization_id AND h.id = m.thread_id AND h.kind = 'channel'
    WHERE m.organization_id = sqlc.arg(organization_id) AND m.created_at < sqlc.arg(before)::timestamptz
      AND m.deleted_at IS NULL AND EXISTS (SELECT 1 FROM internal_messages c WHERE c.organization_id = m.organization_id AND c.parent_id = m.id AND c.created_at >= sqlc.arg(before)::timestamptz)
    ORDER BY m.id LIMIT sqlc.arg(limit_count));

-- name: PurgeWorkAccessReviews :execrows
-- Completed ones, and those a newer quarter has replaced.
DELETE FROM work_access_reviews x
WHERE x.organization_id = sqlc.arg(organization_id) AND x.id IN (
    SELECT v.id FROM work_access_reviews v
    WHERE v.organization_id = sqlc.arg(organization_id) AND v.due_at < sqlc.arg(before)::timestamptz
      AND (EXISTS (SELECT 1 FROM work_access_reviews n WHERE n.organization_id = v.organization_id AND n.period > v.period)
        OR NOT EXISTS (SELECT 1 FROM work_access_review_people p WHERE p.organization_id = v.organization_id AND p.review_id = v.id AND p.reviewed_at IS NULL))
    ORDER BY v.id LIMIT sqlc.arg(limit_count));

-- name: PurgeWorkChatReviews :execrows
-- Decided ones once their access has ended, and requests nobody decided on.
DELETE FROM work_chat_reviews x
WHERE x.organization_id = sqlc.arg(organization_id) AND x.id IN (
    SELECT k.id FROM work_chat_reviews k
    WHERE k.organization_id = sqlc.arg(organization_id) AND COALESCE(GREATEST(k.decided_at, k.expires_at), k.created_at) < sqlc.arg(before)::timestamptz
    ORDER BY k.id LIMIT sqlc.arg(limit_count));

-- name: PurgeWorkChannelMessages :execrows
-- Direct and group chats are not part of work management.
DELETE FROM internal_messages x
WHERE x.organization_id = sqlc.arg(organization_id) AND x.id IN (
    SELECT m.id FROM internal_messages m
    JOIN internal_threads h ON h.organization_id = m.organization_id AND h.id = m.thread_id AND h.kind = 'channel'
    WHERE m.organization_id = sqlc.arg(organization_id) AND m.created_at < sqlc.arg(before)::timestamptz
      AND NOT EXISTS (SELECT 1 FROM internal_messages c WHERE c.organization_id = m.organization_id AND c.parent_id = m.id AND c.created_at >= sqlc.arg(before)::timestamptz)
    ORDER BY m.id LIMIT sqlc.arg(limit_count));

-- name: NextWorkDeparture :one
-- Somebody who comes back meanwhile waits for this lock.
SELECT user_id FROM work_departures
WHERE organization_id = sqlc.arg(organization_id) AND left_at < sqlc.arg(before)::timestamptz
ORDER BY user_id LIMIT 1 FOR UPDATE;

-- name: FinishWorkDeparture :exec
UPDATE work_departures SET left_at = NULL, anonymized_at = now()
WHERE organization_id = sqlc.arg(organization_id) AND user_id = sqlc.arg(user_id);

-- name: CreateAnonymousUser :one
-- Takes the place of one person who left, as ComplianceAnonymousContact does
-- for a contact. Whose place it is, is stored nowhere. It looks like an erased
-- account (AccountDeletionAnonymize).
WITH id AS (SELECT gen_random_uuid() AS uuid)
INSERT INTO users (uuid, email, name, surname, password_hash, password_set, status, deleted_at)
SELECT id.uuid, 'deleted-' || id.uuid::text || '@deleted.invalid', 'Silinmiş kullanıcı', '', '', false, 'disabled', now() FROM id
RETURNING id;

-- name: AnonymizeWorkRecords :one
-- Moves everything of work management that points to the person to somebody
-- else, and returns how many rows that were. What belongs to the membership
-- (roles, assignments, own views and requests) went with it. The audit log is
-- not touched. A test compares the columns with the database.
WITH projects AS (
    UPDATE work_projects x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), members AS (
    UPDATE work_project_members x SET added_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.added_by = sqlc.arg(user_id)::bigint RETURNING 1
), accounts AS (
    UPDATE work_portal_accounts x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), customers AS (
    UPDATE work_project_customers x SET invited_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.invited_by = sqlc.arg(user_id)::bigint RETURNING 1
), roles AS (
    UPDATE work_roles x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), tasks AS (
    UPDATE work_tasks x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), sprints AS (
    UPDATE work_sprints x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), milestones AS (
    UPDATE work_milestones x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), goals AS (
    UPDATE work_goals x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), pages AS (
    UPDATE work_pages x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), page_versions AS (
    UPDATE work_page_versions x SET saved_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.saved_by = sqlc.arg(user_id)::bigint RETURNING 1
), automations AS (
    UPDATE automation_rules x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint AND x.trigger_event LIKE 'work.%' RETURNING 1
), dispatches AS (
    UPDATE work_task_dispatches x SET
        dispatched_by = CASE WHEN x.dispatched_by = sqlc.arg(user_id)::bigint THEN sqlc.arg(anonymous_id)::bigint ELSE x.dispatched_by END,
        ended_by = CASE WHEN x.ended_by = sqlc.arg(user_id)::bigint THEN sqlc.arg(anonymous_id)::bigint ELSE x.ended_by END
    WHERE x.organization_id = sqlc.arg(organization_id) AND sqlc.arg(user_id)::bigint IN (x.dispatched_by, x.ended_by) RETURNING 1
), comments AS (
    UPDATE work_comments x SET author_user_id = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.author_user_id = sqlc.arg(user_id)::bigint RETURNING 1
), mentions AS (
    UPDATE work_comment_mentions x SET user_id = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.user_id = sqlc.arg(user_id)::bigint RETURNING 1
), task_mentions AS (
    UPDATE work_task_mentions x SET user_id = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.user_id = sqlc.arg(user_id)::bigint RETURNING 1
), entries AS (
    UPDATE work_time_entries x SET user_id = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.user_id = sqlc.arg(user_id)::bigint RETURNING 1
), requests AS (
    UPDATE work_access_requests x SET decided_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.decided_by = sqlc.arg(user_id)::bigint RETURNING 1
), reviews AS (
    UPDATE work_access_review_people x SET reviewed_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.reviewed_by = sqlc.arg(user_id)::bigint RETURNING 1
), glass AS (
    UPDATE work_break_glass x SET
        user_id = CASE WHEN x.user_id = sqlc.arg(user_id)::bigint THEN sqlc.arg(anonymous_id)::bigint ELSE x.user_id END,
        revoked_by = CASE WHEN x.revoked_by = sqlc.arg(user_id)::bigint THEN sqlc.arg(anonymous_id)::bigint ELSE x.revoked_by END
    WHERE x.organization_id = sqlc.arg(organization_id) AND sqlc.arg(user_id)::bigint IN (x.user_id, x.revoked_by) RETURNING 1
), chats AS (
    UPDATE work_chat_reviews x SET
        requested_by = CASE WHEN x.requested_by = sqlc.arg(user_id)::bigint THEN sqlc.arg(anonymous_id)::bigint ELSE x.requested_by END,
        decided_by = CASE WHEN x.decided_by = sqlc.arg(user_id)::bigint THEN sqlc.arg(anonymous_id)::bigint ELSE x.decided_by END,
        revoked_by = CASE WHEN x.revoked_by = sqlc.arg(user_id)::bigint THEN sqlc.arg(anonymous_id)::bigint ELSE x.revoked_by END
    WHERE x.organization_id = sqlc.arg(organization_id) AND sqlc.arg(user_id)::bigint IN (x.requested_by, x.decided_by, x.revoked_by) RETURNING 1
), notices AS (
    UPDATE work_privacy_notices x SET published_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.published_by = sqlc.arg(user_id)::bigint RETURNING 1
), reads AS (
    UPDATE work_privacy_reads x SET user_id = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.user_id = sqlc.arg(user_id)::bigint RETURNING 1
), files AS (
    UPDATE attachments x SET uploaded_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND (x.owner_type = 'work_task' OR x.owner_type = 'chat_message' AND EXISTS (SELECT 1 FROM internal_messages m JOIN internal_threads h ON h.organization_id = m.organization_id AND h.id = m.thread_id AND h.kind = 'channel' WHERE m.organization_id = x.organization_id AND m.uuid = x.owner_id)) AND x.uploaded_by = sqlc.arg(user_id)::bigint RETURNING 1
), alerts AS (
    UPDATE work_alerts x SET acknowledged_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.acknowledged_by = sqlc.arg(user_id)::bigint RETURNING 1
), linked AS (
    UPDATE work_requests x SET linked_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.linked_by = sqlc.arg(user_id)::bigint RETURNING 1
), code_settings AS (
    UPDATE work_code_settings x SET updated_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.updated_by = sqlc.arg(user_id)::bigint RETURNING 1
), code_repositories AS (
    UPDATE work_code_repositories x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), task_modules AS (
    UPDATE work_task_code_modules x SET set_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.set_by = sqlc.arg(user_id)::bigint RETURNING 1
), request_modules AS (
    UPDATE work_request_code_modules x SET set_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.set_by = sqlc.arg(user_id)::bigint RETURNING 1
), pre_settings AS (
    UPDATE work_pre_analysis_settings x SET updated_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.updated_by = sqlc.arg(user_id)::bigint RETURNING 1
), pre_analyses AS (
    UPDATE work_pre_analyses x SET edited_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.edited_by = sqlc.arg(user_id)::bigint RETURNING 1
), morning_settings AS (
    UPDATE work_morning_summary_settings x SET updated_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.updated_by = sqlc.arg(user_id)::bigint RETURNING 1
), night_settings AS (
    UPDATE work_night_agent_settings x SET updated_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.updated_by = sqlc.arg(user_id)::bigint RETURNING 1
), overdue_settings AS (
    UPDATE work_overdue_settings x SET updated_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.updated_by = sqlc.arg(user_id)::bigint RETURNING 1
), threads AS (
    UPDATE internal_threads x SET created_by = sqlc.arg(anonymous_id)::bigint WHERE x.organization_id = sqlc.arg(organization_id) AND x.kind = 'channel' AND x.created_by = sqlc.arg(user_id)::bigint RETURNING 1
), messages AS (
    UPDATE internal_messages x SET sender_id = sqlc.arg(anonymous_id)::bigint
    FROM internal_threads h
    WHERE x.organization_id = sqlc.arg(organization_id) AND x.sender_id = sqlc.arg(user_id)::bigint
      AND h.organization_id = x.organization_id AND h.id = x.thread_id AND h.kind = 'channel' RETURNING 1
)
SELECT ((SELECT count(*) FROM projects) + (SELECT count(*) FROM members) + (SELECT count(*) FROM accounts) + (SELECT count(*) FROM customers)
      + (SELECT count(*) FROM roles) + (SELECT count(*) FROM tasks) + (SELECT count(*) FROM dispatches) + (SELECT count(*) FROM comments)
      + (SELECT count(*) FROM mentions) + (SELECT count(*) FROM entries) + (SELECT count(*) FROM requests) + (SELECT count(*) FROM reviews) + (SELECT count(*) FROM glass) + (SELECT count(*) FROM chats)
      + (SELECT count(*) FROM notices) + (SELECT count(*) FROM reads) + (SELECT count(*) FROM files) + (SELECT count(*) FROM threads)
      + (SELECT count(*) FROM messages) + (SELECT count(*) FROM sprints) + (SELECT count(*) FROM milestones) + (SELECT count(*) FROM goals) + (SELECT count(*) FROM alerts)
      + (SELECT count(*) FROM linked) + (SELECT count(*) FROM automations) + (SELECT count(*) FROM task_mentions)
      + (SELECT count(*) FROM pages) + (SELECT count(*) FROM page_versions)
      + (SELECT count(*) FROM code_settings) + (SELECT count(*) FROM code_repositories) + (SELECT count(*) FROM task_modules) + (SELECT count(*) FROM request_modules)
      + (SELECT count(*) FROM pre_settings) + (SELECT count(*) FROM pre_analyses)
      + (SELECT count(*) FROM morning_settings) + (SELECT count(*) FROM night_settings) + (SELECT count(*) FROM overdue_settings))::bigint AS moved;

-- name: ScrubDepartedWorkActivity :exec
-- The copy of the audit log in activity_events may change, and does.
WITH seen AS (
    DELETE FROM work_channel_reads r WHERE r.organization_id = sqlc.arg(organization_id) AND r.user_id = sqlc.arg(user_id)::bigint
)
UPDATE activity_events a SET actor_user_id = NULL, payload = '{}', ip_address = NULL, user_agent = NULL
WHERE a.organization_id = sqlc.arg(organization_id) AND a.actor_user_id = sqlc.arg(user_id)::bigint AND a.action LIKE 'work.%';

-- name: WorkRetentionNotice :one
-- What the notification about the next run says.
SELECT p.*, o.timezone FROM work_retention_policies p
JOIN organizations o ON o.id = p.organization_id
WHERE p.organization_id = sqlc.arg(organization_id);

-- name: WorkDestructionNotice :one
SELECT r.*, o.timezone FROM work_destruction_reports r
JOIN organizations o ON o.id = r.organization_id
WHERE r.organization_id = sqlc.arg(organization_id) AND r.uuid = sqlc.arg(uuid);
