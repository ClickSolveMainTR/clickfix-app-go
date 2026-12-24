-- TMS-44: portal accounts of customers. A customer is a contact, not a user:
-- the account, its sign-in code and its sessions live in their own tables, so
-- nothing issued here can open the panel.

-- email is the address the sign-in code goes to. It is kept apart from
-- contacts.email on purpose: agents and inbound messages change that one, and
-- a changed address must not hand the account to someone else.
-- role: 'own' reaches the customer's own requests, 'all' reaches all requests
-- (TMS-46 applies it to requests).
CREATE TABLE work_portal_accounts (
    id              BIGSERIAL    PRIMARY KEY,
    uuid            UUID         NOT NULL DEFAULT gen_random_uuid(),
    organization_id BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    contact_id      BIGINT       NOT NULL,
    email           TEXT         NOT NULL,
    role            TEXT         NOT NULL DEFAULT 'own',
    status          TEXT         NOT NULL DEFAULT 'active',
    created_by      BIGINT       NULL REFERENCES users (id) ON DELETE SET NULL,
    last_login_at   TIMESTAMPTZ  NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT work_portal_accounts_uuid_uq UNIQUE (uuid),
    CONSTRAINT work_portal_accounts_org_id_uq UNIQUE (organization_id, id),
    CONSTRAINT work_portal_accounts_contact_uq UNIQUE (organization_id, contact_id),
    CONSTRAINT work_portal_accounts_email_uq UNIQUE (organization_id, email),
    CONSTRAINT work_portal_accounts_contact_fk FOREIGN KEY (organization_id, contact_id)
        REFERENCES contacts (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT work_portal_accounts_email_chk CHECK (email = lower(email) AND char_length(email) BETWEEN 3 AND 254),
    CONSTRAINT work_portal_accounts_role_chk CHECK (role IN ('own', 'all')),
    CONSTRAINT work_portal_accounts_status_chk CHECK (status IN ('active', 'disabled'))
);

CREATE TRIGGER trg_work_portal_accounts_set_updated_at
    BEFORE UPDATE ON work_portal_accounts FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- The one valid sign-in code of an account; a new code replaces it.
CREATE TABLE work_portal_codes (
    account_id      BIGINT       PRIMARY KEY,
    organization_id BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    code_hash       TEXT         NOT NULL,
    attempt_count   INTEGER      NOT NULL DEFAULT 0,
    expires_at      TIMESTAMPTZ  NOT NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT work_portal_codes_account_fk FOREIGN KEY (organization_id, account_id)
        REFERENCES work_portal_accounts (organization_id, id) ON DELETE CASCADE
);

-- Only the sha256 hex of the opaque session token is stored.
CREATE TABLE work_portal_sessions (
    id              BIGSERIAL    PRIMARY KEY,
    organization_id BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    account_id      BIGINT       NOT NULL,
    token_hash      TEXT         NOT NULL,
    expires_at      TIMESTAMPTZ  NOT NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT work_portal_sessions_token_uq UNIQUE (token_hash),
    CONSTRAINT work_portal_sessions_account_fk FOREIGN KEY (organization_id, account_id)
        REFERENCES work_portal_accounts (organization_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_work_portal_sessions_account ON work_portal_sessions (organization_id, account_id);

-- Contacts are soft deleted by several paths (panel, import rollback, merge,
-- personal data erasure). The portal account goes with the contact on each.
CREATE FUNCTION delete_work_portal_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM work_portal_accounts WHERE organization_id = NEW.organization_id AND contact_id = NEW.id;
    RETURN NULL;
END;
$$;

CREATE TRIGGER trg_contacts_portal_account
    AFTER UPDATE OF deleted_at ON contacts
    FOR EACH ROW WHEN (NEW.deleted_at IS NOT NULL)
    EXECUTE FUNCTION delete_work_portal_account();

INSERT INTO notification_templates (code, channel, language, subject, body, active) VALUES
    ('work.portal_login_code', 'email', 'tr', '{{organization}} destek portalı giriş kodunuz: {{code}}',
     E'Merhaba {{name}},\n\n{{organization}} destek portalına giriş kodunuz: {{code}}\nKod {{expires_minutes}} dakika geçerlidir ve yalnızca bir kez kullanılabilir.\n\nBu isteği siz yapmadıysanız bu e-postayı yok sayabilirsiniz.', TRUE),
    ('work.portal_login_code', 'email', 'en', 'Your {{organization}} support portal code: {{code}}',
     E'Hello {{name}},\n\nYour code to sign in to the {{organization}} support portal is: {{code}}\nThe code is valid for {{expires_minutes}} minutes and can be used once.\n\nIf you did not request this, you can ignore this email.', TRUE)
ON CONFLICT (code, channel, language) DO NOTHING;
