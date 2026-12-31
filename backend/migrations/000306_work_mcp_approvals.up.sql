-- TMS-66, TMS-70: approvals of MCP tool calls, given by a person in the panel.
-- A sensitive tool (invitation, role change, removal, outbound e-mail) runs
-- once after its approval; the content of a private project is returned for
-- an hour after its approval. Both are bound to the organization, the person,
-- the project and the token family of the connection (it stays the same
-- across refreshes), so another connection or another project gets nothing.
-- Nothing here gives access: the work authz Check still runs on every call.
CREATE TABLE work_mcp_approvals (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    kind            TEXT        NOT NULL CHECK (kind IN ('private_project', 'sensitive_tool')),
    project_id      BIGINT      NULL,
    -- The MCP tool and its arguments: the hash binds the approval to exactly
    -- these arguments, the masked copy is what the panel shows.
    tool            TEXT        NOT NULL CHECK (tool ~ '^[a-z][a-z0-9_]{0,63}$'),
    arguments_hash  BYTEA       NOT NULL CHECK (octet_length(arguments_hash) = 32),
    arguments       JSONB       NOT NULL DEFAULT '{}',
    requested_by    BIGINT      NOT NULL,
    token_family    UUID        NOT NULL,
    grant_uuid      UUID        NOT NULL,
    status          TEXT        NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'approved', 'rejected', 'used', 'expired')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at      TIMESTAMPTZ NULL,
    decided_by      BIGINT      NULL,
    decision_reason TEXT        NULL CHECK (char_length(decision_reason) BETWEEN 1 AND 500),
    -- Pending: until when it can be decided. Approved: decided_at + 1 hour.
    expires_at      TIMESTAMPTZ NOT NULL,
    used_at         TIMESTAMPTZ NULL,
    CONSTRAINT chk_work_mcp_approvals_project CHECK (kind <> 'private_project' OR project_id IS NOT NULL),
    -- Expired is a pending request nobody decided on in time.
    CONSTRAINT chk_work_mcp_approvals_decided CHECK (
        (status IN ('approved', 'rejected', 'used')) = (decided_at IS NOT NULL)
        AND (decided_at IS NULL) = (decided_by IS NULL)
        AND (status = 'rejected' OR decision_reason IS NULL)),
    CONSTRAINT chk_work_mcp_approvals_window CHECK (status NOT IN ('approved', 'used') OR expires_at = decided_at + INTERVAL '1 hour'),
    CONSTRAINT chk_work_mcp_approvals_used CHECK ((status = 'used') = (used_at IS NOT NULL) AND (status <> 'used' OR kind = 'sensitive_tool')),
    CONSTRAINT fk_work_mcp_approvals_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    -- Approvals go with the membership, like the token they are bound to.
    CONSTRAINT fk_work_mcp_approvals_member FOREIGN KEY (organization_id, requested_by)
        REFERENCES organization_members (organization_id, user_id) ON DELETE CASCADE,
    CONSTRAINT fk_work_mcp_approvals_decider FOREIGN KEY (organization_id, decided_by)
        REFERENCES organization_members (organization_id, user_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_work_mcp_approvals_pending ON work_mcp_approvals
    (organization_id, requested_by, kind, COALESCE(project_id, 0), tool, arguments_hash, token_family)
    WHERE status = 'pending';
CREATE INDEX idx_work_mcp_approvals_user ON work_mcp_approvals (organization_id, requested_by, id DESC);
CREATE INDEX idx_work_mcp_approvals_family ON work_mcp_approvals (organization_id, token_family, kind);

-- MCP tool calls are written to the work audit log as client 'mcp' (TMS-65).
ALTER TABLE work_audit_events DROP CONSTRAINT work_audit_events_client_check;
ALTER TABLE work_audit_events ADD CONSTRAINT work_audit_events_client_check
    CHECK (client IN ('web', 'mobile', 'worker', 'mcp'));
