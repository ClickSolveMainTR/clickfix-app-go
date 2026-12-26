-- Quarterly reviews of access (TMS-88). A review is completed when nobody is
-- left to review, missed when a newer quarter began before that, else open.

-- name: GetWorkAccessReviewSettings :one
SELECT * FROM work_access_review_settings WHERE organization_id = sqlc.arg(organization_id);

-- name: SetWorkAccessReviewSettings :one
-- No row: it already was on or off.
INSERT INTO work_access_review_settings (organization_id, enabled, next_run_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(enabled), sqlc.narg(next_run_at))
ON CONFLICT (organization_id) DO UPDATE SET enabled = excluded.enabled, next_run_at = excluded.next_run_at
WHERE work_access_review_settings.enabled <> excluded.enabled
RETURNING *;

-- name: WorkAccessReviewsDue :many
-- Platform-wide worker: the organizations whose quarter has begun.
SELECT organization_id FROM work_access_review_settings
WHERE enabled AND next_run_at <= sqlc.arg(now)::timestamptz
ORDER BY organization_id;

-- name: StartWorkAccessReviews :one
-- Moves the organization to its next quarter. No row: turned off, or another
-- worker made these reviews.
UPDATE work_access_review_settings SET next_run_at = sqlc.arg(next_run_at)::timestamptz
WHERE organization_id = sqlc.arg(organization_id) AND enabled AND next_run_at <= sqlc.arg(now)::timestamptz
RETURNING organization_id;

-- name: CreateWorkAccessReviews :many
-- One review per department with somebody who can open the module, and one for
-- those in no department. Members of a department are its own and those of its
-- teams.
WITH people AS (
    SELECT om.user_id FROM organization_members om
    JOIN users u ON u.id = om.user_id AND u.status = 'active' AND u.deleted_at IS NULL
    WHERE om.organization_id = sqlc.arg(organization_id) AND EXISTS (
        SELECT 1 FROM organization_member_roles mr
        JOIN role_permissions rp ON rp.role_id = mr.role_id
        JOIN permissions p ON p.id = rp.permission_id AND p.slug = 'tenant.work.access'
        WHERE mr.organization_id = om.organization_id AND mr.member_id = om.id)
), membership AS (
    SELECT dm.department_id, dm.user_id FROM department_members dm WHERE dm.organization_id = sqlc.arg(organization_id)
    UNION
    SELECT t.department_id, tm.user_id FROM team_members tm
    JOIN teams t ON t.organization_id = tm.organization_id AND t.id = tm.team_id AND t.department_id IS NOT NULL
    WHERE tm.organization_id = sqlc.arg(organization_id)
), assigned AS (
    SELECT m.department_id, p.user_id FROM people p LEFT JOIN membership m ON m.user_id = p.user_id
), reviews AS (
    INSERT INTO work_access_reviews (organization_id, department_id, period, created_at, due_at)
    SELECT DISTINCT sqlc.arg(organization_id)::bigint, a.department_id, sqlc.arg(period)::date, sqlc.arg(created_at)::timestamptz, sqlc.arg(due_at)::timestamptz
    FROM assigned a
    ON CONFLICT DO NOTHING
    RETURNING id, uuid, organization_id, department_id
), added AS (
    INSERT INTO work_access_review_people (organization_id, review_id, user_id)
    SELECT r.organization_id, r.id, a.user_id FROM reviews r
    JOIN assigned a ON a.department_id IS NOT DISTINCT FROM r.department_id
    RETURNING review_id
)
SELECT r.id, r.uuid, d.uuid AS department_uuid, (SELECT COUNT(*) FROM added x WHERE x.review_id = r.id)::bigint AS people
FROM reviews r LEFT JOIN departments d ON d.organization_id = r.organization_id AND d.id = r.department_id
ORDER BY r.id;

-- name: ListWorkAccessReviews :many
-- Newest quarter first. Without all_reviews only those of the departments.
WITH reviews AS (
    SELECT r.id, r.uuid, r.department_id, d.uuid AS department_uuid, d.name AS department_name, r.period, r.created_at, r.due_at,
           COUNT(p.user_id)::bigint AS people, COUNT(p.reviewed_at)::bigint AS reviewed,
           EXISTS (SELECT 1 FROM work_access_reviews n WHERE n.organization_id = r.organization_id AND n.period > r.period)::boolean AS superseded
    FROM work_access_reviews r
    LEFT JOIN departments d ON d.organization_id = r.organization_id AND d.id = r.department_id
    LEFT JOIN work_access_review_people p ON p.organization_id = r.organization_id AND p.review_id = r.id
    WHERE r.organization_id = sqlc.arg(organization_id)
      AND (sqlc.arg(all_reviews)::boolean OR r.department_id = ANY(sqlc.arg(department_ids)::bigint[]))
      AND (sqlc.narg(uuid)::uuid IS NULL OR r.uuid = sqlc.narg(uuid)::uuid)
    GROUP BY r.id, d.id
), shown AS (
    SELECT v.*, (CASE WHEN v.reviewed = v.people THEN 'completed' WHEN v.superseded THEN 'missed' ELSE 'open' END)::text AS status FROM reviews v
)
SELECT s.id, s.uuid, s.department_id, s.department_uuid, s.department_name, s.period, s.created_at, s.due_at, s.people, s.reviewed, s.status,
       COUNT(*) OVER ()::bigint AS total
FROM shown s
WHERE sqlc.narg(status)::text IS NULL OR s.status = sqlc.narg(status)::text
ORDER BY s.period DESC, lower(s.department_name) NULLS LAST, s.id
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: ListWorkAccessReviewPeople :many
SELECT u.id AS user_id, u.uuid AS user_uuid, u.name, u.surname, p.reviewed_at, b.uuid AS reviewer_uuid, b.name AS reviewer_name, b.surname AS reviewer_surname,
       COUNT(*) OVER ()::bigint AS total
FROM work_access_review_people p
JOIN users u ON u.id = p.user_id
LEFT JOIN users b ON b.id = p.reviewed_by
WHERE p.organization_id = sqlc.arg(organization_id) AND p.review_id = sqlc.arg(review_id)
  AND (sqlc.narg(user_uuid)::uuid IS NULL OR u.uuid = sqlc.narg(user_uuid)::uuid)
ORDER BY lower(u.name), lower(u.surname), u.id
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: LockWorkAccessReview :exec
-- One decision at a time, so exactly one of them completes the review.
SELECT id FROM work_access_reviews WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) FOR UPDATE;

-- name: ReviewWorkAccessPerson :execrows
UPDATE work_access_review_people SET reviewed_at = now(), reviewed_by = sqlc.arg(reviewed_by)::bigint
WHERE organization_id = sqlc.arg(organization_id) AND review_id = sqlc.arg(review_id) AND user_id = sqlc.arg(user_id) AND reviewed_at IS NULL;

-- name: WorkAccessReviewLeft :one
SELECT COUNT(*)::bigint FROM work_access_review_people
WHERE organization_id = sqlc.arg(organization_id) AND review_id = sqlc.arg(review_id) AND reviewed_at IS NULL;

-- name: WorkAccessReviewers :many
-- Who may review a department, or with NULL the people without one: tier 1
-- are its managers, tier 2 the admins and the managers of the organization.
-- Break-glass access does not count. authz decides; this is for telling them
-- and for finding out whether there is anybody else.
WITH given AS (
    SELECT (CASE w.object_type WHEN 'department' THEN 1 ELSE 2 END)::int AS tier, w.subject_type, w.subject_id
    FROM work_relation_tuples w
    WHERE w.organization_id = sqlc.arg(organization_id) AND w.relation = 'manager' AND sqlc.narg(department_id)::bigint IS NOT NULL
      AND (w.object_type = 'organization' OR (w.object_type = 'department' AND w.object_id = sqlc.narg(department_id)::bigint))
      AND (w.expires_at IS NULL OR (w.starts_at <= now() AND w.expires_at > now()))
), people AS (
    SELECT g.tier, g.subject_id AS user_id FROM given g WHERE g.subject_type = 'user'
    UNION
    SELECT g.tier, tm.user_id FROM given g
    JOIN team_members tm ON tm.organization_id = sqlc.arg(organization_id) AND tm.team_id = g.subject_id
    WHERE g.subject_type = 'team'
    UNION
    SELECT g.tier, dm.user_id FROM given g
    JOIN department_members dm ON dm.organization_id = sqlc.arg(organization_id) AND dm.department_id = g.subject_id
    WHERE g.subject_type = 'department'
    UNION
    SELECT g.tier, tm.user_id FROM given g
    JOIN teams t ON t.organization_id = sqlc.arg(organization_id) AND t.department_id = g.subject_id
    JOIN team_members tm ON tm.organization_id = t.organization_id AND tm.team_id = t.id
    WHERE g.subject_type = 'department'
), allowed AS (
    SELECT om.user_id, bool_or(p.slug = 'tenant.work.admin') AS admin
    FROM organization_members om
    JOIN users u ON u.id = om.user_id AND u.status = 'active' AND u.deleted_at IS NULL
    JOIN organization_member_roles mr ON mr.organization_id = om.organization_id AND mr.member_id = om.id
    JOIN role_permissions rp ON rp.role_id = mr.role_id
    JOIN permissions p ON p.id = rp.permission_id AND p.slug IN ('tenant.work.access', 'tenant.work.admin')
    WHERE om.organization_id = sqlc.arg(organization_id)
    GROUP BY om.user_id HAVING bool_or(p.slug = 'tenant.work.access')
)
SELECT a.user_id, MIN(COALESCE(p.tier, 2))::int AS tier
FROM allowed a LEFT JOIN people p ON p.user_id = a.user_id
WHERE p.user_id IS NOT NULL OR a.admin
GROUP BY a.user_id
ORDER BY tier, a.user_id;

-- name: WorkAccessReviewNotice :one
-- What the notification says. people are the ids in the review.
SELECT r.department_id, r.period, r.due_at, o.timezone,
       ARRAY(SELECT p.user_id FROM work_access_review_people p WHERE p.organization_id = r.organization_id AND p.review_id = r.id)::bigint[] AS people
FROM work_access_reviews r JOIN organizations o ON o.id = r.organization_id
WHERE r.organization_id = sqlc.arg(organization_id) AND r.uuid = sqlc.arg(uuid);

-- name: WorkPersonGrants :many
-- Every role given to the person directly, now or once it starts, also on
-- teams and where there is no project. What comes through a team or department
-- is not here.
SELECT w.object_type, w.object_id, w.relation, w.starts_at, w.expires_at, r.uuid AS role_uuid, COALESCE(r.name, '')::text AS role_name,
       COALESCE(r.permissions, '{}')::text[] AS permissions,
       COALESCE(p.uuid, d.uuid, t.uuid, o.uuid)::uuid AS object_uuid, COALESCE(p.name, d.name, t.name, o.name, '')::text AS object_name,
       (COALESCE(p.privacy, '') = 'private')::boolean AS private, (p.archived_at IS NOT NULL)::boolean AS archived
FROM work_relation_tuples w
LEFT JOIN work_roles r ON r.organization_id = w.organization_id AND r.id = w.role_id
LEFT JOIN work_projects p ON w.object_type = 'project' AND p.organization_id = w.organization_id AND p.id = w.object_id
LEFT JOIN departments d ON w.object_type = 'department' AND d.organization_id = w.organization_id AND d.id = w.object_id
LEFT JOIN teams t ON w.object_type = 'team' AND t.organization_id = w.organization_id AND t.id = w.object_id
LEFT JOIN organizations o ON w.object_type = 'organization' AND o.id = w.object_id
WHERE w.organization_id = sqlc.arg(organization_id) AND w.subject_type = 'user' AND w.subject_id = sqlc.arg(user_id) AND w.relation <> 'parent'
  AND (w.expires_at IS NULL OR w.expires_at > now())
ORDER BY array_position(ARRAY['organization', 'department', 'team', 'project'], w.object_type), object_name, w.id;
