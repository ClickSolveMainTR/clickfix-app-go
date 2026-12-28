-- The announcement channels go with their threads; a scope keeps its chat channel.
DELETE FROM internal_threads t USING work_channels c
WHERE c.organization_id = t.organization_id AND c.thread_id = t.id AND c.announcement;

DROP INDEX uq_work_channels_department;
DROP INDEX uq_work_channels_team;
DROP INDEX uq_work_channels_project;

ALTER TABLE work_channels DROP COLUMN announcement;

CREATE UNIQUE INDEX uq_work_channels_department
    ON work_channels (organization_id, department_id)
    WHERE department_id IS NOT NULL;

CREATE UNIQUE INDEX uq_work_channels_team
    ON work_channels (organization_id, team_id)
    WHERE team_id IS NOT NULL;

CREATE UNIQUE INDEX uq_work_channels_project
    ON work_channels (organization_id, project_id)
    WHERE project_id IS NOT NULL;
