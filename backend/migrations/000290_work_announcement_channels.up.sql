-- Announcement channels (TMS-42): beside its chat channel a department, team or
-- project can have one that only its managers write in.
ALTER TABLE work_channels ADD COLUMN announcement BOOLEAN NOT NULL DEFAULT false;

DROP INDEX uq_work_channels_department;
DROP INDEX uq_work_channels_team;
DROP INDEX uq_work_channels_project;

CREATE UNIQUE INDEX uq_work_channels_department
    ON work_channels (organization_id, department_id, announcement)
    WHERE department_id IS NOT NULL;

CREATE UNIQUE INDEX uq_work_channels_team
    ON work_channels (organization_id, team_id, announcement)
    WHERE team_id IS NOT NULL;

CREATE UNIQUE INDEX uq_work_channels_project
    ON work_channels (organization_id, project_id, announcement)
    WHERE project_id IS NOT NULL;
