-- TMS-54: a git repository linked to a project. Each link has its own webhook
-- secret, so a delivery proves who configured the repository and one
-- organization cannot receive another's events by naming its repository.
CREATE TABLE work_git_repositories (
    id                 BIGSERIAL PRIMARY KEY,
    uuid               UUID NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id    BIGINT NOT NULL,
    project_id         BIGINT NOT NULL,
    provider           TEXT NOT NULL CHECK (provider IN ('github')),
    repository         TEXT NOT NULL CHECK (length(repository) BETWEEN 3 AND 200),
    webhook_secret_enc TEXT NOT NULL,
    last_delivery_at   TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_work_git_repositories_project FOREIGN KEY (organization_id, project_id)
        REFERENCES work_projects (organization_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_work_git_repositories_project
    ON work_git_repositories (organization_id, project_id, provider, lower(repository));
