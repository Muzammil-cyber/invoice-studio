-- +goose Up
-- Recurring "usual monthly" invoices. A schedule holds the content to copy
-- (lines, rates, currency, taxes, discount, terms, template) and when to copy
-- it. A background job creates DRAFTS only: it never issues or sends anything.
--
-- Idempotency: one recurring_runs row per (schedule, period_start), created in
-- the same transaction as the draft. A second job run for the same period, at
-- the same time or later, finds the row and creates nothing. Deleting a draft
-- keeps its run (invoice_id becomes NULL), so it is not created again.
-- Changing a schedule never changes drafts it already created: they are
-- ordinary invoices.
CREATE TABLE recurring_schedules (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    business_profile_id uuid NOT NULL REFERENCES business_profiles (id),
    client_id           uuid NOT NULL REFERENCES clients (id),
    name                text NOT NULL CHECK (name <> ''),
    status              text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'ended')),
    frequency           text NOT NULL CHECK (frequency IN ('weekly', 'monthly', 'quarterly', 'yearly')),
    -- Monthly, quarterly and yearly: the day of the month (clamped to short
    -- months), or the last day when last_day_of_month. Weekly runs on the start
    -- date's weekday; quarterly and yearly count months from the start date.
    day_of_month        int CHECK (day_of_month BETWEEN 1 AND 31),
    last_day_of_month   boolean NOT NULL DEFAULT false,
    start_date          date NOT NULL,
    next_run_date       date,                         -- NULL once ended
    end_date            date,                         -- no runs after this date
    max_runs            int CHECK (max_runs > 0),     -- stop after this many drafts
    runs_created        int NOT NULL DEFAULT 0 CHECK (runs_created >= 0),
    -- Content copied onto every draft (rates exactly as stored here).
    currency            char(3) NOT NULL,
    title               text NOT NULL DEFAULT 'Invoice',
    reference           text NOT NULL DEFAULT '',
    notes               text NOT NULL DEFAULT '',
    footer              text NOT NULL DEFAULT '',
    template_id         text NOT NULL DEFAULT 'grid',
    tax_base            text NOT NULL DEFAULT 'after_discount' CHECK (tax_base IN ('after_discount', 'before_discount')),
    discount_kind       text CHECK (discount_kind IN ('percent', 'fixed')),
    discount_value      numeric(20,4),
    payment_terms_days  int NOT NULL DEFAULT 14 CHECK (payment_terms_days BETWEEN 0 AND 365),
    source_invoice_id   uuid REFERENCES invoices (id) ON DELETE SET NULL,
    last_error          text NOT NULL DEFAULT '',     -- why the last attempt made no draft
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CHECK ((discount_kind IS NULL) = (discount_value IS NULL)),
    CHECK (end_date IS NULL OR end_date >= start_date),
    CHECK (status = 'ended' OR next_run_date IS NOT NULL)
);
CREATE INDEX recurring_schedules_due ON recurring_schedules (next_run_date) WHERE status = 'active';
CREATE INDEX recurring_schedules_client ON recurring_schedules (client_id);

CREATE TABLE recurring_schedule_lines (
    schedule_id uuid NOT NULL REFERENCES recurring_schedules (id) ON DELETE CASCADE,
    position    int NOT NULL,
    description text NOT NULL,                        -- may contain placeholders such as {month}
    details     text NOT NULL DEFAULT '',
    quantity    numeric(20,4) NOT NULL CHECK (quantity > 0),
    unit        text NOT NULL DEFAULT '',
    unit_price  numeric(20,4) NOT NULL CHECK (unit_price >= 0),
    PRIMARY KEY (schedule_id, position)
);

CREATE TABLE recurring_schedule_taxes (
    schedule_id uuid NOT NULL REFERENCES recurring_schedules (id) ON DELETE CASCADE,
    position    int NOT NULL,
    name        text NOT NULL,
    rate        numeric(9,4) NOT NULL CHECK (rate >= 0 AND rate <= 100),
    PRIMARY KEY (schedule_id, position)
);

CREATE TABLE recurring_schedule_charges (
    schedule_id uuid NOT NULL REFERENCES recurring_schedules (id) ON DELETE CASCADE,
    position    int NOT NULL,
    name        text NOT NULL,
    amount      numeric(20,4) NOT NULL CHECK (amount >= 0),
    PRIMARY KEY (schedule_id, position)
);

-- One row per period a schedule has produced a draft for.
CREATE TABLE recurring_runs (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    schedule_id  uuid NOT NULL REFERENCES recurring_schedules (id),
    run_date     date NOT NULL,                       -- the scheduled date (the draft's issue date)
    period_start date NOT NULL,
    period_end   date NOT NULL,
    invoice_id   uuid REFERENCES invoices (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (schedule_id, period_start)
);
CREATE INDEX recurring_runs_invoice ON recurring_runs (invoice_id) WHERE invoice_id IS NOT NULL;

-- +goose Down
DROP TABLE recurring_runs, recurring_schedule_charges, recurring_schedule_taxes, recurring_schedule_lines, recurring_schedules;
