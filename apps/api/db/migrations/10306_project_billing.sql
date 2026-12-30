-- +goose Up
-- A project's billing is a recurring schedule linked to the project, so client,
-- currency and payment terms are entered once, on the project. bill_time
-- schedules take their lines from the project's unbilled time on each run.
ALTER TABLE recurring_schedules
    ADD COLUMN project_id uuid REFERENCES projects (id),
    ADD COLUMN bill_time  boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT recurring_schedules_time_needs_project CHECK (NOT bill_time OR project_id IS NOT NULL);
CREATE UNIQUE INDEX recurring_schedules_project ON recurring_schedules (project_id) WHERE status <> 'ended';

-- +goose Down
ALTER TABLE recurring_schedules
    DROP CONSTRAINT recurring_schedules_time_needs_project,
    DROP COLUMN bill_time,
    DROP COLUMN project_id;
