ALTER TABLE work_git_repositories ADD CONSTRAINT uq_work_git_repositories_org_id UNIQUE (organization_id, id);

-- TMS-55: the branches, commits and pull requests that name a task's code.
-- Unlinking the repository removes them.
CREATE TABLE work_task_git_links (
    organization_id BIGINT NOT NULL,
    task_id         BIGINT NOT NULL,
    repository_id   BIGINT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('branch', 'commit', 'pull_request')),
    external_id     TEXT NOT NULL,
    title           TEXT NOT NULL,
    url             TEXT NOT NULL,
    state           TEXT NOT NULL CHECK (state IN ('', 'open', 'draft', 'merged', 'closed', 'deleted')),
    -- When the host last changed it: an older delivery does not overwrite.
    source_at       TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (organization_id, task_id, repository_id, kind, external_id),
    CONSTRAINT fk_work_task_git_links_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_work_task_git_links_repository FOREIGN KEY (organization_id, repository_id)
        REFERENCES work_git_repositories (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_task_git_links_source
    ON work_task_git_links (organization_id, repository_id, kind, external_id);
