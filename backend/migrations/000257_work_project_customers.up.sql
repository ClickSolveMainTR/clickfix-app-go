-- TMS-45: customers of a project and their invitations.
--
-- One row is one customer of one project: an open invitation until it is
-- accepted (account_id is NULL), then the customer's access to the project.
-- Withdrawing the invitation and ending the access both delete the row.
--
-- role counts in this project only: 'own' reaches the customer's own
-- requests, 'all' reaches all requests a customer may see (TMS-46 applies it).
-- Only the sha256 hex of the link's token is stored.
CREATE TABLE work_project_customers (
    id              BIGSERIAL    PRIMARY KEY,
    uuid            UUID         NOT NULL DEFAULT gen_random_uuid(),
    organization_id BIGINT       NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    project_id      BIGINT       NOT NULL,
    email           TEXT         NOT NULL,
    role            TEXT         NOT NULL DEFAULT 'own',
    token_hash      TEXT         NOT NULL,
    expires_at      TIMESTAMPTZ  NOT NULL,
    account_id      BIGINT       NULL,
    accepted_at     TIMESTAMPTZ  NULL,
    invited_by      BIGINT       NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT work_project_customers_uuid_uq UNIQUE (uuid),
    CONSTRAINT work_project_customers_token_uq UNIQUE (token_hash),
    CONSTRAINT work_project_customers_email_uq UNIQUE (organization_id, project_id, email),
    CONSTRAINT work_project_customers_project_fk FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT work_project_customers_account_fk FOREIGN KEY (organization_id, account_id)
        REFERENCES work_portal_accounts (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT work_project_customers_email_chk CHECK (email = lower(email) AND char_length(email) BETWEEN 3 AND 254),
    CONSTRAINT work_project_customers_role_chk CHECK (role IN ('own', 'all')),
    CONSTRAINT work_project_customers_accepted_chk CHECK ((account_id IS NULL) = (accepted_at IS NULL))
);

CREATE INDEX idx_work_project_customers_account ON work_project_customers (organization_id, account_id);
CREATE INDEX idx_work_project_customers_email ON work_project_customers (organization_id, email);

CREATE TRIGGER trg_work_project_customers_set_updated_at
    BEFORE UPDATE ON work_project_customers FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO notification_templates (code, channel, language, subject, body, active) VALUES
    ('work.portal_invitation', 'email', 'tr', '{{organization}} sizi destek portalına davet ediyor',
     E'Merhaba,\n\n{{inviter}} sizi {{organization}} destek portalında {{project}} projesine davet etti.\n\nHesabınızı açmak için bağlantıyı kullanın:\n{{link}}\n\nBağlantı {{expires_at}} tarihine kadar geçerlidir. Bu daveti beklemiyorsanız bu e-postayı yok sayabilirsiniz.', TRUE),
    ('work.portal_invitation', 'email', 'en', '{{organization}} invited you to their support portal',
     E'Hello,\n\n{{inviter}} invited you to the {{project}} project in the {{organization}} support portal.\n\nOpen the link to set up your account:\n{{link}}\n\nThe link is valid until {{expires_at}}. If you did not expect this invitation, you can ignore this email.', TRUE)
ON CONFLICT (code, channel, language) DO NOTHING;
