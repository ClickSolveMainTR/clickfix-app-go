-- TMS-24: comments on tasks, who they mention and their earlier texts.
-- Deleting a comment deletes both with it: a secret written by mistake must
-- not stay. The audit log keeps that it was there.
CREATE TABLE work_comments (
    id              BIGSERIAL   PRIMARY KEY,
    uuid            UUID        NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT      NOT NULL,
    task_id         BIGINT      NOT NULL,
    author_user_id  BIGINT      NULL REFERENCES users (id) ON DELETE SET NULL,
    body            TEXT        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    edited_at       TIMESTAMPTZ NULL,
    CONSTRAINT uq_work_comments_org_id UNIQUE (organization_id, id),
    CONSTRAINT chk_work_comments_body CHECK (length(btrim(body)) > 0),
    CONSTRAINT fk_work_comments_task FOREIGN KEY (organization_id, task_id)
        REFERENCES work_tasks (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_comments_task ON work_comments (organization_id, task_id, id DESC);

CREATE TABLE work_comment_mentions (
    organization_id BIGINT NOT NULL,
    comment_id      BIGINT NOT NULL,
    user_id         BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (organization_id, comment_id, user_id),
    CONSTRAINT fk_work_comment_mentions_comment FOREIGN KEY (organization_id, comment_id)
        REFERENCES work_comments (organization_id, id) ON DELETE CASCADE
);

-- Only the author edits, so the editor is not stored.
CREATE TABLE work_comment_edits (
    id              BIGSERIAL   PRIMARY KEY,
    organization_id BIGINT      NOT NULL,
    comment_id      BIGINT      NOT NULL,
    previous_body   TEXT        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_work_comment_edits_comment FOREIGN KEY (organization_id, comment_id)
        REFERENCES work_comments (organization_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_work_comment_edits_comment ON work_comment_edits (organization_id, comment_id, id);
