-- TMS-44: portal accounts of customers.

-- name: WorkPortalOrganization :one
-- The organization of a portal address; suspended ones and those outside
-- their access window have no portal.
SELECT id, uuid, slug, name, status FROM organizations
WHERE slug = sqlc.arg(slug) AND deleted_at IS NULL AND status = 'active'
  AND access_starts_at <= NOW() AND (access_ends_at IS NULL OR access_ends_at > NOW());

-- name: WorkPortalContact :one
-- Locked so the contact cannot be deleted while its account is created.
SELECT id, email FROM contacts
WHERE organization_id = sqlc.arg(organization_id) AND uuid = sqlc.arg(uuid) AND deleted_at IS NULL
FOR SHARE;

-- name: CreateWorkPortalAccount :one
INSERT INTO work_portal_accounts (organization_id, contact_id, email, role, created_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(contact_id), sqlc.arg(email), sqlc.arg(role), sqlc.narg(created_by))
RETURNING *;

-- name: ListWorkPortalAccounts :many
SELECT a.*, c.uuid AS contact_uuid, c.name AS contact_name
FROM work_portal_accounts a
JOIN contacts c ON c.organization_id = a.organization_id AND c.id = a.contact_id
WHERE a.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(contact_uuid)::uuid IS NULL OR c.uuid = sqlc.narg(contact_uuid)::uuid)
  AND (sqlc.arg(q)::text = '' OR strpos(a.email, lower(sqlc.arg(q)::text)) > 0 OR strpos(lower(c.name), lower(sqlc.arg(q)::text)) > 0)
ORDER BY a.email
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkPortalAccounts :one
SELECT count(*)
FROM work_portal_accounts a
JOIN contacts c ON c.organization_id = a.organization_id AND c.id = a.contact_id
WHERE a.organization_id = sqlc.arg(organization_id)
  AND (sqlc.narg(contact_uuid)::uuid IS NULL OR c.uuid = sqlc.narg(contact_uuid)::uuid)
  AND (sqlc.arg(q)::text = '' OR strpos(a.email, lower(sqlc.arg(q)::text)) > 0 OR strpos(lower(c.name), lower(sqlc.arg(q)::text)) > 0);

-- name: GetWorkPortalAccount :one
SELECT a.*, c.uuid AS contact_uuid, c.name AS contact_name
FROM work_portal_accounts a
JOIN contacts c ON c.organization_id = a.organization_id AND c.id = a.contact_id
WHERE a.organization_id = sqlc.arg(organization_id) AND a.uuid = sqlc.arg(uuid)
FOR UPDATE OF a;

-- name: UpdateWorkPortalAccount :exec
UPDATE work_portal_accounts SET role = sqlc.arg(role), status = sqlc.arg(status)
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: DeleteWorkPortalAccount :execrows
DELETE FROM work_portal_accounts WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: MoveWorkPortalAccount :exec
-- Contact merge: the account follows to the surviving contact unless that one
-- has its own; the one left behind goes with the merged contact.
UPDATE work_portal_accounts a SET contact_id = sqlc.arg(into_id)
WHERE a.organization_id = sqlc.arg(organization_id) AND a.contact_id = sqlc.arg(from_id)
  AND NOT EXISTS (
    SELECT 1 FROM work_portal_accounts o
    WHERE o.organization_id = a.organization_id AND o.contact_id = sqlc.arg(into_id));

-- name: ListWorkPortalAccountsForExport :many
SELECT uuid, email, role, status, last_login_at, created_at FROM work_portal_accounts
WHERE organization_id = sqlc.arg(organization_id) AND contact_id = sqlc.arg(contact_id);

-- name: WorkPortalLoginAccount :one
-- An account that may sign in: active, and the contact is not blocked.
SELECT a.id, a.uuid, a.email, a.role, c.uuid AS contact_uuid, c.name AS contact_name, c.locale
FROM work_portal_accounts a
JOIN contacts c ON c.organization_id = a.organization_id AND c.id = a.contact_id
WHERE a.organization_id = sqlc.arg(organization_id) AND a.email = sqlc.arg(email)
  AND a.status = 'active' AND NOT c.blocked AND c.deleted_at IS NULL;

-- name: SetWorkPortalCode :exec
INSERT INTO work_portal_codes (account_id, organization_id, code_hash, expires_at)
VALUES (sqlc.arg(account_id), sqlc.arg(organization_id), sqlc.arg(code_hash), sqlc.arg(expires_at))
ON CONFLICT (account_id) DO UPDATE SET
    code_hash = EXCLUDED.code_hash, expires_at = EXCLUDED.expires_at, attempt_count = 0, created_at = NOW()
WHERE work_portal_codes.organization_id = EXCLUDED.organization_id;

-- name: SpendWorkPortalCodeAttempt :one
-- Counts the attempt before the code is compared, so parallel guesses cannot
-- get more tries than the limit.
UPDATE work_portal_codes SET attempt_count = attempt_count + 1
WHERE organization_id = sqlc.arg(organization_id) AND account_id = sqlc.arg(account_id)
  AND expires_at > NOW() AND attempt_count < sqlc.arg(max_attempts)::int
RETURNING code_hash;

-- name: UseWorkPortalCode :execrows
DELETE FROM work_portal_codes
WHERE organization_id = sqlc.arg(organization_id) AND account_id = sqlc.arg(account_id) AND code_hash = sqlc.arg(code_hash);

-- name: DeleteWorkPortalCode :exec
DELETE FROM work_portal_codes WHERE organization_id = sqlc.arg(organization_id) AND account_id = sqlc.arg(account_id);

-- name: MarkWorkPortalLogin :execrows
-- Nothing changes when the account was disabled in the meantime.
UPDATE work_portal_accounts SET last_login_at = NOW()
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id) AND status = 'active';

-- name: CreateWorkPortalSession :exec
INSERT INTO work_portal_sessions (organization_id, account_id, token_hash, expires_at)
VALUES (sqlc.arg(organization_id), sqlc.arg(account_id), sqlc.arg(token_hash), sqlc.arg(expires_at));

-- name: GetWorkPortalSession :one
-- Read on every portal request, so a disabled account or a blocked contact is
-- out at once.
SELECT a.id, a.uuid, a.email, a.role, a.contact_id, c.uuid AS contact_uuid, c.name AS contact_name, c.company_id
FROM work_portal_sessions s
JOIN work_portal_accounts a ON a.organization_id = s.organization_id AND a.id = s.account_id
JOIN contacts c ON c.organization_id = a.organization_id AND c.id = a.contact_id
WHERE s.organization_id = sqlc.arg(organization_id) AND s.token_hash = sqlc.arg(token_hash) AND s.expires_at > NOW()
  AND a.status = 'active' AND NOT c.blocked AND c.deleted_at IS NULL;

-- name: DeleteWorkPortalSession :exec
DELETE FROM work_portal_sessions WHERE organization_id = sqlc.arg(organization_id) AND token_hash = sqlc.arg(token_hash);

-- name: DeleteWorkPortalSessions :exec
DELETE FROM work_portal_sessions WHERE organization_id = sqlc.arg(organization_id) AND account_id = sqlc.arg(account_id);

-- name: DeleteExpiredWorkPortalSessions :exec
DELETE FROM work_portal_sessions
WHERE organization_id = sqlc.arg(organization_id) AND account_id = sqlc.arg(account_id) AND expires_at <= NOW();

-- name: WorkPortalAccountOfContact :one
-- The portal account that reads the replies to a contact (TMS-47).
SELECT uuid FROM work_portal_accounts
WHERE organization_id = sqlc.arg(organization_id) AND contact_id = sqlc.arg(contact_id) AND status = 'active';
