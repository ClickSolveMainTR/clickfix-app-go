-- TMS-13: break-glass access. Somebody with tenant.work.break_glass makes
-- themselves a manager of the whole organization in work management for a few
-- hours at most. The access queries read the open rows here; nothing is
-- written to work_relation_tuples, so a role the person already has keeps its
-- own window. Rows stay as history.
CREATE TABLE work_break_glass (
    id                 BIGSERIAL PRIMARY KEY,
    uuid               UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id    BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    user_id            BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    reason             TEXT        NOT NULL,
    starts_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at         TIMESTAMPTZ NOT NULL,
    revoked_at         TIMESTAMPTZ NULL,
    revoked_by         BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    -- When the expiry job wrote the end to the audit log.
    expiry_recorded_at TIMESTAMPTZ NULL,
    CONSTRAINT chk_work_break_glass_reason CHECK (char_length(reason) BETWEEN 10 AND 500),
    CONSTRAINT chk_work_break_glass_window CHECK (expires_at > starts_at AND expires_at - starts_at <= INTERVAL '4 hours')
);
CREATE INDEX idx_work_break_glass_organization ON work_break_glass (organization_id, id DESC);
CREATE INDEX idx_work_break_glass_user ON work_break_glass (user_id, expires_at) WHERE revoked_at IS NULL;
CREATE INDEX idx_work_break_glass_due ON work_break_glass (expires_at)
    WHERE revoked_at IS NULL AND expiry_recorded_at IS NULL;

CREATE CONSTRAINT TRIGGER trg_work_break_glass_authz_version
    AFTER INSERT OR UPDATE OF expires_at, revoked_at OR DELETE ON work_break_glass
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION bump_work_authz_version();

-- Leaving the organization or closing the account ends it now, for good. The
-- expiry job reports the end.
CREATE FUNCTION end_work_break_glass() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'users' THEN
        UPDATE work_break_glass
        SET starts_at = LEAST(starts_at, now() - INTERVAL '1 second'), expires_at = now()
        WHERE user_id = NEW.id AND revoked_at IS NULL AND expires_at > now();
    ELSE
        UPDATE work_break_glass
        SET starts_at = LEAST(starts_at, now() - INTERVAL '1 second'), expires_at = now()
        WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id
          AND revoked_at IS NULL AND expires_at > now();
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER trg_organization_members_end_break_glass AFTER DELETE ON organization_members
    FOR EACH ROW EXECUTE FUNCTION end_work_break_glass();
CREATE TRIGGER trg_users_end_break_glass AFTER UPDATE OF status ON users FOR EACH ROW
    WHEN (NEW.status = 'disabled' AND OLD.status <> 'disabled')
    EXECUTE FUNCTION end_work_break_glass();

INSERT INTO permissions (name, slug) VALUES
    ('Use break-glass access in work management', 'tenant.work.break_glass')
ON CONFLICT (slug) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.scope = 'tenant'
  AND r.organization_id IS NULL
  AND r.slug IN ('owner', 'admin')
  AND p.slug = 'tenant.work.break_glass'
ON CONFLICT DO NOTHING;
