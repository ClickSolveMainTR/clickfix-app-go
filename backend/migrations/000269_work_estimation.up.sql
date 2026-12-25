-- Estimation measure of projects (TMS-30). NULL on a project follows the
-- default of its owner department, which is 'none' when it has no row.
ALTER TABLE work_projects
    ADD COLUMN estimation_measure TEXT CHECK (estimation_measure IN ('none', 'story_points'));

ALTER TABLE work_tasks
    ADD COLUMN story_points SMALLINT CHECK (story_points BETWEEN 0 AND 999);

CREATE TABLE work_department_settings (
    organization_id    BIGINT      NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    department_id      BIGINT      NOT NULL,
    estimation_measure TEXT        NOT NULL CHECK (estimation_measure IN ('none', 'story_points')),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, department_id),
    FOREIGN KEY (organization_id, department_id) REFERENCES departments (organization_id, id) ON DELETE CASCADE
);
