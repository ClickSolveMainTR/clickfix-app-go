-- TMS-45: customers of a project and their invitations.

-- name: CreateWorkProjectCustomer :one
INSERT INTO work_project_customers (organization_id, project_id, email, role, token_hash, expires_at, invited_by)
VALUES (sqlc.arg(organization_id), sqlc.arg(project_id), sqlc.arg(email), sqlc.arg(role), sqlc.arg(token_hash), sqlc.arg(expires_at), sqlc.narg(invited_by))
RETURNING *;

-- name: ListWorkProjectCustomers :many
-- The name is the contact's, known once the invitation is accepted.
SELECT pc.uuid, pc.email, pc.role, pc.expires_at, pc.accepted_at, pc.created_at,
       COALESCE(a.status, '')::text AS account_status, COALESCE(c.name, '')::text AS contact_name
FROM work_project_customers pc
LEFT JOIN work_portal_accounts a ON a.organization_id = pc.organization_id AND a.id = pc.account_id
LEFT JOIN contacts c ON c.organization_id = a.organization_id AND c.id = a.contact_id
WHERE pc.organization_id = sqlc.arg(organization_id) AND pc.project_id = sqlc.arg(project_id)
ORDER BY pc.email
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountWorkProjectCustomers :one
SELECT count(*) FROM work_project_customers
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id);

-- name: RenewWorkProjectInvitation :one
-- A new link; the old one stops working. No row when it was accepted.
UPDATE work_project_customers SET token_hash = sqlc.arg(token_hash), expires_at = sqlc.arg(expires_at)
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND uuid = sqlc.arg(uuid)
  AND accepted_at IS NULL
RETURNING *;

-- name: DeleteWorkProjectCustomer :execrows
DELETE FROM work_project_customers
WHERE organization_id = sqlc.arg(organization_id) AND project_id = sqlc.arg(project_id) AND uuid = sqlc.arg(uuid);

-- name: GetWorkPortalInvitation :one
-- The invitation of a link. Archived projects take no customers.
SELECT pc.id, pc.uuid, pc.project_id, pc.email, pc.role, pc.expires_at, pc.accepted_at, p.uuid AS project_uuid, p.name AS project_name
FROM work_project_customers pc
JOIN work_projects p ON p.organization_id = pc.organization_id AND p.id = pc.project_id AND p.archived_at IS NULL
WHERE pc.organization_id = sqlc.arg(organization_id) AND pc.token_hash = sqlc.arg(token_hash);

-- name: LockWorkPortalInvitation :one
-- Read again under the project's lock: the link may have been used, renewed or
-- withdrawn in the meantime.
SELECT * FROM work_project_customers
WHERE organization_id = sqlc.arg(organization_id) AND token_hash = sqlc.arg(token_hash)
FOR UPDATE;

-- name: AcceptWorkPortalInvitation :exec
UPDATE work_project_customers SET account_id = sqlc.arg(account_id), accepted_at = NOW()
WHERE organization_id = sqlc.arg(organization_id) AND id = sqlc.arg(id);

-- name: WorkPortalAccountByEmail :one
SELECT a.id, a.uuid, a.status, c.blocked
FROM work_portal_accounts a
JOIN contacts c ON c.organization_id = a.organization_id AND c.id = a.contact_id
WHERE a.organization_id = sqlc.arg(organization_id) AND a.email = sqlc.arg(email)
FOR SHARE OF a, c;

-- name: WorkPortalContactBlocked :one
SELECT EXISTS (
    SELECT 1 FROM contacts
    WHERE organization_id = sqlc.arg(organization_id) AND lower(email) = sqlc.arg(email)::text
      AND blocked AND deleted_at IS NULL);

-- name: WorkPortalContactByEmail :one
-- The contact a new account goes to. Whoever chats in the widget may type any
-- address, so an unverified contact with a widget identity is not taken: its
-- visitor would share the customer's requests.
SELECT c.id FROM contacts c
WHERE c.organization_id = sqlc.arg(organization_id) AND lower(c.email) = sqlc.arg(email)::text AND c.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM work_portal_accounts a WHERE a.organization_id = c.organization_id AND a.contact_id = c.id)
  AND (c.verified_at IS NOT NULL OR NOT EXISTS (
    SELECT 1 FROM contact_identities i
    WHERE i.organization_id = c.organization_id AND i.contact_id = c.id AND i.channel_type = 'widget'))
ORDER BY c.id
LIMIT 1
FOR SHARE OF c;

-- name: ListWorkProjectCustomersForExport :many
SELECT pc.uuid, p.name AS project, pc.email, pc.role, pc.expires_at, pc.accepted_at, pc.created_at
FROM work_project_customers pc
JOIN work_projects p ON p.organization_id = pc.organization_id AND p.id = pc.project_id
LEFT JOIN work_portal_accounts a ON a.organization_id = pc.organization_id AND a.id = pc.account_id
WHERE pc.organization_id = sqlc.arg(organization_id)
  AND (a.contact_id = sqlc.arg(contact_id) OR (pc.account_id IS NULL AND pc.email = lower(sqlc.arg(email)::text)))
ORDER BY pc.id;

-- name: DeleteOpenWorkPortalInvitations :exec
-- Personal data erasure; accepted ones go with the account.
DELETE FROM work_project_customers
WHERE organization_id = sqlc.arg(organization_id) AND email = lower(sqlc.arg(email)::text) AND accepted_at IS NULL;
