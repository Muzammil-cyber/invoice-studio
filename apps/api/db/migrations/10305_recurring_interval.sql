-- +goose Up
-- Custom repeats: "every N" days, weeks, months or years, counted from the start
-- date (for example every 4 weeks). Existing schedules repeat every 1.
ALTER TABLE recurring_schedules DROP CONSTRAINT recurring_schedules_frequency_check;
ALTER TABLE recurring_schedules ADD CONSTRAINT recurring_schedules_frequency_check
    CHECK (frequency IN ('daily', 'weekly', 'monthly', 'quarterly', 'yearly'));
ALTER TABLE recurring_schedules ADD COLUMN repeat_every int NOT NULL DEFAULT 1 CHECK (repeat_every BETWEEN 1 AND 366);

-- +goose Down
-- Fails if a daily schedule exists. Other custom schedules fall back to every 1.
ALTER TABLE recurring_schedules DROP COLUMN repeat_every;
ALTER TABLE recurring_schedules DROP CONSTRAINT recurring_schedules_frequency_check;
ALTER TABLE recurring_schedules ADD CONSTRAINT recurring_schedules_frequency_check
    CHECK (frequency IN ('weekly', 'monthly', 'quarterly', 'yearly'));
